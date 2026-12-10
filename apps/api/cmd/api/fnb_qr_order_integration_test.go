//go:build integration

package main

// MOD-04 (docs/specs/modules/fnb-qr-order.md): the public order page, prices read from the catalog,
// accepting and rejecting at the till through the mutation fnb.qr_order.resolve, the pulled entity
// fnb_qr_order, and isolation between businesses as pos_app. Real Postgres, through core/sync and the
// handlers main.go registers.

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	platformapi "pos/api/internal/core/platform/api"
	syncapi "pos/api/internal/core/sync/api"
	apihttp "pos/api/internal/http"
	"pos/api/internal/modules/fnbqrorder"
	"pos/api/internal/modules/fnbqrorder/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/tenant"
)

type qrWorld struct {
	*tablesWorld
	qr            *fnbqrorder.Service
	tok1, tok2    string // QR tokens of tables 1 and 2 of shop a
	group, optBig uuid.UUID
	optExtra      uuid.UUID
	sized         uuid.UUID // the variant that asks the required size
}

func newQrWorld(t *testing.T) *qrWorld {
	t.Helper()
	tw := newTablesWorld(t)
	registerQrOrderSync(tw.salesWorld.svc, tw.found.Modules)
	w := &qrWorld{tablesWorld: tw, qr: fnbqrorder.NewService(tenant.New(tw.d.App), tw.found.Modules, nil)}
	ctx := context.Background()
	ov, err := w.qr.Overview(ctx, w.a.biz, []uuid.UUID{w.a.outlet})
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range ov.Tables {
		switch x.TableID {
		case w.t1:
			w.tok1 = x.Token
		case w.t2:
			w.tok2 = x.Token
		}
	}
	if len(w.tok1) != api.TokenLen || len(w.tok2) != api.TokenLen || w.tok1 == w.tok2 {
		t.Fatalf("tokens %q %q", w.tok1, w.tok2)
	}
	// Coffee asks one required size (Rp0 or Rp3.000) and one optional extra (Rp2.000).
	w.group, w.optBig, w.optExtra = uuid.New(), uuid.New(), uuid.New()
	// A product of its own (coffee and tea share one product in the base world): "Kopi Susu", Rp15.000.
	product := uuid.New()
	w.sized = uuid.New()
	w.exec(t, w.a.biz, `insert into products (id, business_id, name) values ($1, $2, 'Kopi Susu')`, product, w.a.biz)
	w.exec(t, w.a.biz, `insert into product_variants (id, business_id, product_id, is_default, sku, price, cost) values ($1, $2, $3, true, 'KS-1', 15000, 6000)`, w.sized, w.a.biz, product)
	w.exec(t, w.a.biz, `insert into modifier_groups (id, business_id, name, min_select, max_select) values ($1, $2, 'Ukuran', 1, 1)`, w.group, w.a.biz)
	w.exec(t, w.a.biz, `insert into modifiers (id, business_id, group_id, name, price_delta) values ($1, $2, $3, 'Besar', 3000)`, w.optBig, w.a.biz, w.group)
	w.exec(t, w.a.biz, `insert into modifiers (id, business_id, group_id, name, price_delta) values ($1, $2, $3, 'Biasa', 0)`, w.optExtra, w.a.biz, w.group)
	w.exec(t, w.a.biz, `insert into product_modifier_groups (business_id, product_id, group_id) values ($1, $2, $3)`, w.a.biz, product, w.group)
	return w
}

func (w *qrWorld) scan(t *testing.T, biz uuid.UUID, q string, dst any, args ...any) {
	t.Helper()
	ctx := context.Background()
	tx, err := w.d.Owner.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, "select set_config('app.business_id', $1, true)", biz.String()); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(ctx, q, args...).Scan(dst); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

func (w *qrWorld) order(variant uuid.UUID, qty int, mods ...uuid.UUID) api.NewOrder {
	return api.NewOrder{ID: uuid.New(), CustomerName: "Sari", Lines: []api.NewLine{{VariantID: variant, Qty: qty, ModifierIDs: mods}}}
}

func wantProblem(t *testing.T, err error, code string) {
	t.Helper()
	var pe *apperr.Error
	if err == nil || !asProblem(err, &pe) || pe.Code() != code {
		t.Fatalf("error %v, want code %s", err, code)
	}
}

func asProblem(err error, target **apperr.Error) bool {
	for err != nil {
		if e, ok := err.(*apperr.Error); ok {
			*target = e
			return true
		}
		u, ok := err.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}

// pulledQr reads the entity fnb_qr_order as device K1 of shop a pulls it (latest state; nil = archived).
func (w *qrWorld) pulledQr(t *testing.T) map[uuid.UUID]*struct {
	TableName string `json:"table_name"`
	Subtotal  int64  `json:"subtotal"`
	Lines     []struct {
		UnitPrice int64 `json:"unit_price"`
		Qty       int   `json:"qty"`
		Modifiers []struct {
			Name string `json:"name"`
		} `json:"modifiers"`
		ModifiersTotal int64 `json:"modifiers_total"`
	} `json:"lines"`
} {
	t.Helper()
	type row = struct {
		TableName string `json:"table_name"`
		Subtotal  int64  `json:"subtotal"`
		Lines     []struct {
			UnitPrice int64 `json:"unit_price"`
			Qty       int   `json:"qty"`
			Modifiers []struct {
				Name string `json:"name"`
			} `json:"modifiers"`
			ModifiersTotal int64 `json:"modifiers_total"`
		} `json:"lines"`
	}
	out := map[uuid.UUID]*row{}
	cursor := int64(0)
	for {
		page, err := w.salesWorld.svc.Pull(context.Background(), w.a.dev(), cursor, 500)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range page.Changes {
			if c.Entity != api.EntityOrder {
				continue
			}
			if c.Op == "archive" || len(c.Data) == 0 {
				out[c.EntityID] = nil
				continue
			}
			var r row
			if err := json.Unmarshal(c.Data, &r); err != nil {
				t.Fatal(err)
			}
			out[c.EntityID] = &r
		}
		if page.Cursor == cursor || len(page.Changes) == 0 {
			return out
		}
		cursor = page.Cursor
	}
}

func (w *qrWorld) resolve(t *testing.T, payload map[string]any, at time.Time) syncapi.Result {
	t.Helper()
	return w.mut(t, w.a.dev(), api.MutationResolve, payload, at)
}

func TestQrOrderFromScanToOpenBill(t *testing.T) {
	w := newQrWorld(t)
	ctx := context.Background()

	menu, err := w.qr.Menu(ctx, w.tok1)
	if err != nil || !menu.Accepting || menu.TableName != "Meja 1" || len(menu.Products) < 2 {
		t.Fatalf("menu %+v %v", menu, err)
	}
	raw, _ := json.Marshal(menu)
	if strings.Contains(strings.ToLower(string(raw)), "cost") {
		t.Fatalf("the menu exposes a cost: %s", raw)
	}

	// 2 coffee (Rp15.000) with the Rp3.000 size: Rp36.000, from the catalog.
	in := w.order(w.sized, 2, w.optBig)
	in.Lines = append(in.Lines, api.NewLine{VariantID: w.a.tea, Qty: 1, Note: "tanpa es"})
	got, err := w.qr.Submit(ctx, w.tok1, in)
	if err != nil || got.Status != api.StatusPending || got.Subtotal != 56000 || got.TableName != "Meja 1" || len(got.Lines) != 2 {
		t.Fatalf("submit %+v %v", got, err)
	}
	// A resend (double tap) is the same request.
	again, err := w.qr.Submit(ctx, w.tok1, in)
	if err != nil || again.ID != got.ID || again.Subtotal != 56000 {
		t.Fatalf("resend %+v %v", again, err)
	}
	if n := w.count(t, w.a.biz, `select count(*) from fnb_qr_orders`); n != 1 {
		t.Fatalf("%d requests after a resend", n)
	}
	// Nothing reached the sale tables: a waiting request is not an order.
	if n := w.count(t, w.a.biz, `select count(*) from orders`); n != 0 {
		t.Fatalf("%d orders made by a guest", n)
	}

	// The device pulls it with the frozen prices.
	p := w.pulledQr(t)[in.ID]
	if p == nil || p.Subtotal != 56000 || p.TableName != "Meja 1" || len(p.Lines) != 2 || p.Lines[0].UnitPrice != 15000 ||
		p.Lines[0].ModifiersTotal != 3000 || p.Lines[0].Modifiers[0].Name != "Besar" {
		t.Fatalf("pulled %+v", p)
	}

	// The cashier accepts: the device saves the bill, then resolves. The request leaves the list.
	at := time.Now().UTC().Add(-time.Minute)
	billID, _ := w.saveOpen(t, at)
	want(t, w.resolve(t, map[string]any{"qr_order_id": in.ID, "decision": "accept", "order_id": billID}, at), syncapi.Applied, "")
	if p := w.pulledQr(t)[in.ID]; p != nil {
		t.Fatalf("an accepted request is still pulled: %+v", p)
	}
	st, err := w.qr.Status(ctx, w.tok1, in.ID)
	if err != nil || st.Status != api.StatusAccepted {
		t.Fatalf("status %+v %v", st, err)
	}
	// Resolving it again is nothing; a second bill from the same request is flagged for review.
	want(t, w.resolve(t, map[string]any{"qr_order_id": in.ID, "decision": "accept", "order_id": billID}, at), syncapi.Applied, "")
	other, p2 := openBill(w.a, "dine_in", at)
	want(t, w.mut(t, w.a.dev(), "order.save_open", p2, at), syncapi.Applied, "")
	if r := w.resolve(t, map[string]any{"qr_order_id": in.ID, "decision": "accept", "order_id": other}, at); r.Outcome != syncapi.NeedsReview || r.Code != api.ReviewDoubleAccept {
		t.Fatalf("double accept: %+v", r)
	}

	// Reject with a reason: the guest sees it.
	in2 := w.order(w.a.tea, 1)
	if _, err := w.qr.Submit(ctx, w.tok2, in2); err != nil {
		t.Fatal(err)
	}
	want(t, w.resolve(t, map[string]any{"qr_order_id": in2.ID, "decision": "reject", "reason": "Habis"}, at), syncapi.Applied, "")
	st, err = w.qr.Status(ctx, w.tok2, in2.ID)
	if err != nil || st.Status != api.StatusRejected || st.Reason != "Habis" {
		t.Fatalf("status %+v %v", st, err)
	}
	// A request of table 2 is not readable with the token of table 1.
	_, err = w.qr.Status(ctx, w.tok1, in2.ID)
	wantProblem(t, err, "qr_order_not_found")
}

func TestQrOrderRefusesWhatItShould(t *testing.T) {
	w := newQrWorld(t)
	ctx := context.Background()
	submit := func(in api.NewOrder) error { _, err := w.qr.Submit(ctx, w.tok1, in); return err }

	// Unknown, malformed, other business, and the required choice.
	_, err := w.qr.Menu(ctx, "short")
	wantProblem(t, err, "qr_not_found")
	_, err = w.qr.Menu(ctx, strings.Repeat("A", api.TokenLen))
	wantProblem(t, err, "qr_not_found")
	wantProblem(t, submit(w.order(w.b.coffee, 1)), "unknown_item")                         // a product of business b
	wantProblem(t, submit(w.order(uuid.New(), 1)), "unknown_item")                         // not in any catalog
	wantProblem(t, submit(w.order(w.sized, 1)), "invalid_selection")                       // the size is required
	wantProblem(t, submit(w.order(w.sized, 1, w.optBig, w.optExtra)), "invalid_selection") // max one
	wantProblem(t, submit(w.order(w.sized, 1, uuid.New())), "unknown_item")
	wantProblem(t, submit(w.order(w.a.tea, 1, w.optBig)), "unknown_item") // an option of another product
	wantProblem(t, submit(w.order(w.a.tea, 0)), "invalid_payload")
	wantProblem(t, submit(w.order(w.a.tea, api.MaxQtyPerLine+1)), "invalid_payload")
	many := w.order(w.a.tea, 20)
	many.Lines = append(many.Lines, api.NewLine{VariantID: w.a.tea, Qty: 20}, api.NewLine{VariantID: w.a.tea, Qty: 20}, api.NewLine{VariantID: w.a.tea, Qty: 1})
	wantProblem(t, submit(many), "invalid_payload") // 61 portions
	empty := w.order(w.a.tea, 1)
	empty.Lines = nil
	wantProblem(t, submit(empty), "invalid_payload")
	long := w.order(w.a.tea, 1)
	long.Note = strings.Repeat("x", api.MaxOrderNote+1)
	wantProblem(t, submit(long), "invalid_payload")
	if n := w.count(t, w.a.biz, `select count(*) from fnb_qr_orders`); n != 0 {
		t.Fatalf("refused requests left %d rows", n)
	}

	// Closed: nothing is taken, the page says so, waiting ones can still be decided.
	if err := w.qr.SetAccepting(ctx, w.a.biz, false); err != nil {
		t.Fatal(err)
	}
	menu, err := w.qr.Menu(ctx, w.tok1)
	if err != nil || menu.Accepting || len(menu.Products) != 0 {
		t.Fatalf("closed menu %+v %v", menu, err)
	}
	wantProblem(t, submit(w.order(w.a.tea, 1)), "qr_closed")
	if err := w.qr.SetAccepting(ctx, w.a.biz, true); err != nil {
		t.Fatal(err)
	}

	// Too many waiting at one table.
	for i := 0; i < api.MaxPendingPerTable; i++ {
		if err := submit(w.order(w.a.tea, 1)); err != nil {
			t.Fatal(err)
		}
	}
	wantProblem(t, submit(w.order(w.a.tea, 1)), "qr_pending_limit")
	if _, err := w.qr.Submit(ctx, w.tok2, w.order(w.a.tea, 1)); err != nil { // another table is not affected
		t.Fatal(err)
	}

	// A rotated token stops working at once; the new one works.
	rot, err := w.qr.Rotate(ctx, w.a.biz, auth.ScopeAll(), w.t1)
	if err != nil || rot.Token == w.tok1 || rot.Pending != api.MaxPendingPerTable {
		t.Fatalf("rotate %+v %v", rot, err)
	}
	_, err = w.qr.Menu(ctx, w.tok1)
	wantProblem(t, err, "qr_not_found")
	if _, err := w.qr.Menu(ctx, rot.Token); err != nil {
		t.Fatal(err)
	}
	// An outlet-restricted account cannot rotate a table of another outlet.
	_, err = w.qr.Rotate(ctx, w.a.biz, auth.ScopeOf([]uuid.UUID{w.a.otherOutlet}), w.t1)
	if err == nil {
		t.Fatal("rotated a table outside the account's outlets")
	}

	// Module off: the QR looks unknown, the admin and the mutation say not active; data stays.
	if _, err := w.found.Modules.Disable(ctx, w.a.biz, api.Key, platformapi.Actor{}); err != nil {
		t.Fatal(err)
	}
	_, err = w.qr.Menu(ctx, rot.Token)
	wantProblem(t, err, "qr_not_found")
	_, err = w.qr.Submit(ctx, rot.Token, w.order(w.a.tea, 1))
	wantProblem(t, err, "qr_not_found")
	_, err = w.qr.Overview(ctx, w.a.biz, nil)
	wantProblem(t, err, "module_not_active")
	var rid uuid.UUID
	w.scan(t, w.a.biz, `select id from fnb_qr_orders limit 1`, &rid)
	want(t, w.resolve(t, map[string]any{"qr_order_id": rid, "decision": "reject"}, time.Now().UTC()), syncapi.Rejected, "module_not_active")
	if _, err := w.found.Modules.Enable(ctx, w.a.biz, api.Key, platformapi.Actor{}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.qr.Menu(ctx, rot.Token); err != nil {
		t.Fatalf("after switching on again: %v", err)
	}
}

func TestQrResolveIsRefusedWhenItShould(t *testing.T) {
	w := newQrWorld(t)
	ctx := context.Background()
	at := time.Now().UTC().Add(-time.Minute)
	in := w.order(w.a.tea, 1)
	if _, err := w.qr.Submit(ctx, w.tok1, in); err != nil {
		t.Fatal(err)
	}
	want(t, w.resolve(t, map[string]any{"qr_order_id": uuid.New(), "decision": "reject"}, at), syncapi.Rejected, "unknown_qr_order")
	want(t, w.resolve(t, map[string]any{"qr_order_id": in.ID, "decision": "maybe"}, at), syncapi.Rejected, "invalid_payload")
	want(t, w.resolve(t, map[string]any{"qr_order_id": in.ID, "decision": "accept"}, at), syncapi.Rejected, "invalid_payload")
	want(t, w.resolve(t, map[string]any{"qr_order_id": in.ID, "decision": "accept", "order_id": uuid.New()}, at), syncapi.Rejected, "unknown_order")
	want(t, w.resolve(t, map[string]any{"decision": "reject"}, at), syncapi.Rejected, "invalid_payload")
	// A device of another outlet of the same business cannot decide it.
	other := syncapi.Device{BusinessID: w.a.biz, OutletID: w.a.otherOutlet, ID: w.a.device, Role: syncapi.RoleCashier}
	want(t, w.mut(t, other, api.MutationResolve, map[string]any{"qr_order_id": in.ID, "decision": "reject"}, at), syncapi.Rejected, "wrong_scope")
	// Without the right the actor is refused.
	w.exec(t, w.a.biz, `update memberships set permissions_remove = array['qrorder.confirm'] where id = $1`, w.a.cashier)
	want(t, w.resolve(t, map[string]any{"qr_order_id": in.ID, "decision": "reject"}, at), syncapi.Rejected, "forbidden")
	w.exec(t, w.a.biz, `update memberships set permissions_remove = '{}' where id = $1`, w.a.cashier)
	if n := w.count(t, w.a.biz, `select count(*) from fnb_qr_orders where status = 'pending'`); n != 1 {
		t.Fatalf("refused decisions changed the request: %d pending", n)
	}
	want(t, w.resolve(t, map[string]any{"qr_order_id": in.ID, "decision": "reject"}, at), syncapi.Applied, "")
}

// The public HTTP surface: the browser sends no price (and a forged one is ignored), the body must be JSON,
// and a flood is slowed down per address and per table.
func TestQrPublicHTTP(t *testing.T) {
	w := newQrWorld(t)
	h := apihttp.New(apihttp.Deps{Log: slog.New(slog.NewTextHandler(io.Discard, nil)), FnbQrPublic: w.qr, FnbQrAdmin: w.qr})
	do := func(method, path, ctype, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if ctype != "" {
			req.Header.Set("Content-Type", ctype)
		}
		req.RemoteAddr = "203.0.113.7:4444"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	rec := do("GET", "/v1/public/qr/"+w.tok1, "", "")
	if rec.Code != 200 || rec.Header().Get("Cache-Control") != "no-store" || !strings.Contains(rec.Header().Get("X-Robots-Tag"), "noindex") {
		t.Fatalf("menu %d %v", rec.Code, rec.Header())
	}
	if strings.Contains(rec.Body.String(), "cost") {
		t.Fatalf("menu exposes cost: %s", rec.Body)
	}

	// A forged price and a forged total are not read: the stored price is the catalog's.
	id := uuid.New()
	body := `{"id":"` + id.String() + `","total":1,"subtotal":1,"lines":[{"variant_id":"` + w.a.tea.String() + `","qty":2,"unit_price":1,"price":1,"gross":1}]}`
	rec = do("POST", "/v1/public/qr/"+w.tok1+"/orders", "application/json", body)
	var placed struct {
		Status   string `json:"status"`
		Subtotal int64  `json:"subtotal"`
	}
	if rec.Code != 201 || json.Unmarshal(rec.Body.Bytes(), &placed) != nil || placed.Subtotal != 40000 || placed.Status != "pending" {
		t.Fatalf("forged order %d %s", rec.Code, rec.Body)
	}
	var price int64
	w.scan(t, w.a.biz, `select unit_price from fnb_qr_order_lines limit 1`, &price)
	if price != 20000 {
		t.Fatalf("stored price %d, want the catalog's 20000", price)
	}
	rec = do("GET", "/v1/public/qr/"+w.tok1+"/orders/"+id.String(), "", "")
	if rec.Code != 200 {
		t.Fatalf("status %d %s", rec.Code, rec.Body)
	}

	// CSRF-style: a form post (text/plain, urlencoded) is refused before anything is read.
	for _, ct := range []string{"text/plain", "application/x-www-form-urlencoded", ""} {
		if rec := do("POST", "/v1/public/qr/"+w.tok1+"/orders", ct, body); rec.Code != 400 {
			t.Fatalf("content type %q: %d", ct, rec.Code)
		}
	}
	if rec := do("GET", "/v1/public/qr/"+strings.Repeat("Z", 22), "", ""); rec.Code != 404 {
		t.Fatalf("unknown token %d", rec.Code)
	}

	// Rate limit: a flood from one address is stopped (the first one and the refused ones above count).
	var last int
	for i := 0; i < apihttp.PublicQrSubmitLimit+2; i++ {
		nb := bytes.ReplaceAll([]byte(body), []byte(id.String()), []byte(uuid.New().String()))
		last = do("POST", "/v1/public/qr/"+w.tok2+"/orders", "application/json", string(nb)).Code
		if last == 429 {
			break
		}
	}
	if last != 429 {
		t.Fatalf("no 429 after %d submits from one address", apihttp.PublicQrSubmitLimit+2)
	}
}

// Isolation as pos_app: business b reads nothing of the requests, lines or tokens of business a, and
// cannot decide a request of a. Without the business a lookup shows only the token it is given.
func TestQrOrdersAreIsolatedBetweenBusinesses(t *testing.T) {
	w := newQrWorld(t)
	ctx := context.Background()
	in := w.order(w.a.tea, 1)
	if _, err := w.qr.Submit(ctx, w.tok1, in); err != nil {
		t.Fatal(err)
	}
	app := tenant.New(w.d.App)
	if err := app.Tx(ctx, w.b.biz, func(ctx context.Context, tx pgx.Tx) error {
		var orders, lines, tokens, settings int
		if err := tx.QueryRow(ctx, `select (select count(*) from fnb_qr_orders), (select count(*) from fnb_qr_order_lines),
			(select count(*) from fnb_qr_tables), (select count(*) from fnb_qr_settings)`).Scan(&orders, &lines, &tokens, &settings); err != nil {
			return err
		}
		if orders+lines+tokens+settings != 0 {
			t.Errorf("business b reads %d requests, %d lines, %d tokens, %d settings of business a", orders, lines, tokens, settings)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// Without a business the tokens are invisible; the lookup shows the one row of the token it holds.
	if err := app.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `select count(*) from fnb_qr_tables`).Scan(&n); err != nil || n != 0 {
			t.Errorf("global transaction sees %d tokens (%v)", n, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.LookupTx(ctx, tenant.Lookup{QRToken: w.tok1}, func(ctx context.Context, tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `select count(*) from fnb_qr_tables`).Scan(&n); err != nil || n != 1 {
			t.Errorf("lookup sees %d tokens (%v), want 1", n, err)
		}
		// A SELECT-only policy: the update either fails or touches no row (it must never change one).
		if tag, err := tx.Exec(ctx, `update fnb_qr_tables set token = 'x'`); err == nil && tag.RowsAffected() != 0 {
			t.Error("a lookup transaction changed a token")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// A device of business b cannot decide the request of business a.
	bdev := w.b.dev()
	raw, _ := json.Marshal(map[string]any{"qr_order_id": in.ID, "decision": "reject"})
	m := syncapi.Mutation{ID: uuid.New(), DeviceSeq: 1, Type: api.MutationResolve, CreatedAt: time.Now().UTC().Add(-time.Second), ActorID: w.b.cashier, Payload: raw}
	res, _, err := w.salesWorld.svc.Push(ctx, bdev, []syncapi.Mutation{m})
	if err != nil || len(res) != 1 || res[0].Outcome != syncapi.Rejected || res[0].Code != "unknown_qr_order" {
		t.Fatalf("business b decided a request of business a: %+v %v", res, err)
	}
	if n := w.count(t, w.a.biz, `select count(*) from fnb_qr_orders where status = 'pending'`); n != 1 {
		t.Fatalf("%d pending after the foreign attempt", n)
	}
}

// Guests of one cafe share one address: a room of them loading the menu and polling their status is not a
// flood. The real read limit is per table, and one table's limit does not touch another's.
func TestQrSharedWifiIsNotAFlood(t *testing.T) {
	w := newQrWorld(t)
	h := apihttp.New(apihttp.Deps{Log: slog.New(slog.NewTextHandler(io.Discard, nil)), FnbQrPublic: w.qr, FnbQrAdmin: w.qr})
	get := func(path string) int {
		req := httptest.NewRequest("GET", path, nil)
		req.RemoteAddr = "198.51.100.9:5555" // the cafe's one outgoing address
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	// 8 guests: a menu load and a minute of polling every 4 seconds (15 reads) each.
	for guest := 0; guest < 8; guest++ {
		if c := get("/v1/public/qr/" + w.tok1); c != 200 {
			t.Fatalf("guest %d menu: %d", guest, c)
		}
		for i := 0; i < 15; i++ {
			if c := get("/v1/public/qr/" + w.tok1 + "/orders/" + uuid.NewString()); c != 404 {
				t.Fatalf("guest %d poll %d: %d, want 404 (unknown order, not 429)", guest, i, c)
			}
		}
	}
	// A hammered table is limited on its own, and the answer says when to come back.
	var limited bool
	for i := 0; i < apihttp.PublicQrTableReadLimit+5 && !limited; i++ {
		req := httptest.NewRequest("GET", "/v1/public/qr/"+w.tok1, nil)
		req.RemoteAddr = "198.51.100.9:5555"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code == 429 {
			limited = rec.Header().Get("Retry-After") != ""
		}
	}
	if !limited {
		t.Fatal("a hammered table was never limited, or the 429 had no Retry-After")
	}
	if c := get("/v1/public/qr/" + w.tok2); c != 200 {
		t.Fatalf("another table of the same address: %d, want 200", c)
	}
}

// The outlet's own price (PKG-01) is what the guest sees and pays, as at the till.
func TestQrUsesTheOutletPrice(t *testing.T) {
	w := newQrWorld(t)
	ctx := context.Background()
	w.exec(t, w.a.biz, `insert into variant_outlet_prices (business_id, outlet_id, variant_id, price) values ($1, $2, $3, 25000)`, w.a.biz, w.a.outlet, w.a.tea)
	menu, err := w.qr.Menu(ctx, w.tok1)
	if err != nil {
		t.Fatal(err)
	}
	var seen int64
	for _, p := range menu.Products {
		for _, v := range p.Variants {
			if v.ID == w.a.tea {
				seen = v.Price
			}
		}
	}
	if seen != 25000 {
		t.Fatalf("menu price %d, want the outlet's 25000", seen)
	}
	got, err := w.qr.Submit(ctx, w.tok1, w.order(w.a.tea, 2))
	if err != nil || got.Subtotal != 50000 {
		t.Fatalf("submit %+v %v, want 50000", got, err)
	}
	// Another variant without an override keeps the catalog price.
	got, err = w.qr.Submit(ctx, w.tok1, w.order(w.a.coffee, 1))
	if err != nil || got.Subtotal != 15000 {
		t.Fatalf("submit %+v %v, want 15000", got, err)
	}
}

// A required group whose options were all archived is not on the menu and must not block the product.
func TestQrRequiredGroupWithoutOptionsDoesNotBlock(t *testing.T) {
	w := newQrWorld(t)
	ctx := context.Background()
	w.exec(t, w.a.biz, `update modifiers set archived_at = now() where group_id = $1`, w.group)
	menu, err := w.qr.Menu(ctx, w.tok1)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range menu.Products {
		for _, g := range p.Groups {
			if g.ID == w.group {
				t.Fatal("a group without options is on the menu")
			}
		}
	}
	if got, err := w.qr.Submit(ctx, w.tok1, w.order(w.sized, 1)); err != nil || got.Subtotal != 15000 {
		t.Fatalf("submit %+v %v", got, err)
	}
}

// Invisible format characters (zero width, bidi overrides) are dropped from what a guest types.
func TestQrGuestTextLosesInvisibleCharacters(t *testing.T) {
	w := newQrWorld(t)
	in := w.order(w.a.tea, 1)
	in.CustomerName = "Sa\u202eri\u200b"
	in.Lines[0].Note = "\u2066tanpa\u200d es"
	if _, err := w.qr.Submit(context.Background(), w.tok1, in); err != nil {
		t.Fatal(err)
	}
	var name, note string
	w.scan(t, w.a.biz, `select customer_name from fnb_qr_orders limit 1`, &name)
	w.scan(t, w.a.biz, `select note from fnb_qr_order_lines limit 1`, &note)
	if name != "Sari" || note != "tanpa es" {
		t.Fatalf("stored %q and %q", name, note)
	}
}

// Parallel submits to one table cannot pass the cap of waiting requests (the count is locked per table).
func TestQrPendingCapHoldsUnderParallelSubmits(t *testing.T) {
	w := newQrWorld(t)
	ctx := context.Background()
	const tries = 14
	results := make(chan error, tries)
	for i := 0; i < tries; i++ {
		go func() {
			_, err := w.qr.Submit(ctx, w.tok1, w.order(w.a.tea, 1))
			results <- err
		}()
	}
	ok := 0
	for i := 0; i < tries; i++ {
		if err := <-results; err == nil {
			ok++
		}
	}
	if ok != api.MaxPendingPerTable {
		t.Fatalf("%d parallel submits succeeded, want exactly %d", ok, api.MaxPendingPerTable)
	}
}

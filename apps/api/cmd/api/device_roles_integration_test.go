//go:build integration

package main

// PKG-02 (docs/specs/device-roles.md): pairing devices with a role, what each role may call, the kiosk order that
// lands in the QR inbox, the queue board and the customer display feed. Real Postgres, real route policy, as pos_app.

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

type roleDevice struct {
	id    uuid.UUID
	token string
	code  string
	resp  map[string]any
}

// pairRole makes a pairing code with a role as the owner and pairs a device with it.
func (w *authWorld) drPair(t *testing.T, owner *browser, outlet uuid.UUID, role, ip string) roleDevice {
	t.Helper()
	body := `{"outlet_id":"` + outlet.String() + `","role":"` + role + `"`
	if role == "kiosk" {
		body += `,"exit_pin":"246810"`
	}
	body += `}`
	r, o := owner.send("POST", "/v1/devices/pairing-codes", body, "X-Business-Id", w.biz.String(), "X-CSRF-Token", owner.csrf)
	owner.want(r, o, 201, "")
	r, o = w.pair(t, ip, o["code"].(string))
	owner.want(r, o, 201, "")
	id, _ := uuid.Parse(o["device_id"].(string))
	return roleDevice{id: id, token: o["device_token"].(string), code: o["device_code"].(string), resp: o}
}

func (w *authWorld) drAs(t *testing.T, d roleDevice, method, path, body string) (*http.Response, map[string]any) {
	t.Helper()
	return w.newBrowser(t).send(method, path, body, "Authorization", "Bearer "+d.token, "X-Business-Id", w.biz.String())
}

func TestDeviceRolesOverHTTP(t *testing.T) {
	w := newCatalogWorld(t)
	owner := w.newBrowser(t)
	w.member(t, w.biz, owner.signUp("081111111111", "rahasia-owner"), "owner")
	outlet := w.outlet(t, w.biz)
	cashier := roleDevice{token: w.deviceToken}

	var cust, queue, kiosk roleDevice
	t.Run("a pairing code carries the role, default cashier, unknown refused", func(t *testing.T) {
		r, o := owner.send("POST", "/v1/devices/pairing-codes", `{"outlet_id":"`+outlet.String()+`","role":"admin"}`,
			"X-Business-Id", w.biz.String(), "X-CSRF-Token", owner.csrf)
		if r.StatusCode != 422 {
			t.Fatalf("unknown role: %d %v", r.StatusCode, o)
		}
		def := w.drPair(t, owner, outlet, "cashier", "203.0.113.1")
		if def.resp["role"] != "cashier" || def.resp["cash_drawer_id"] == nil {
			t.Fatalf("cashier: %v", def.resp)
		}
		cust = w.drPair(t, owner, outlet, "customer_display", "203.0.113.2")
		queue = w.drPair(t, owner, outlet, "queue_display", "203.0.113.3")
		kiosk = w.drPair(t, owner, outlet, "kiosk", "203.0.113.4")
		for _, d := range []roleDevice{cust, queue, kiosk} {
			if d.resp["cash_drawer_id"] != nil {
				t.Fatalf("a %v got a cash drawer", d.resp["role"])
			}
		}
		var roles string
		if err := w.d.Owner.QueryRow(context.Background(), `select string_agg(role, ',' order by role) from devices where id = any($1)`,
			[]uuid.UUID{cust.id, queue.id, kiosk.id}).Scan(&roles); err != nil || roles != "customer_display,kiosk,queue_display" {
			t.Fatalf("roles %q %v", roles, err)
		}
		if n := w.countRows(t, `select count(*) from cash_drawers where device_id = any(array['`+cust.id.String()+`','`+queue.id.String()+`','`+kiosk.id.String()+`']::uuid[])`); n != 0 {
			t.Fatalf("%d cash drawers for non-cashier devices", n)
		}
	})

	t.Run("a display token reads and pushes nothing of the till", func(t *testing.T) {
		push := `{"mutations":[{"mutation_id":"` + uuid.NewString() + `","device_seq":1,"type":"order.complete","created_at":"` + w.clk.t.Format(time.RFC3339) +
			`","actor_id":"` + uuid.NewString() + `","payload":{}}]}`
		for _, d := range []roleDevice{cust, queue} {
			for _, c := range [][2]string{
				{"POST", "/v1/sync/push"}, {"GET", "/v1/sync/pull?cursor=0"}, {"GET", "/v1/sync/bootstrap"},
				{"GET", "/v1/products"}, {"GET", "/v1/categories"}, {"GET", "/v1/payment-intents/" + uuid.NewString()},
			} {
				body := ""
				if c[0] == "POST" {
					body = push
				}
				r, o := w.drAs(t, d, c[0], c[1], body)
				if r.StatusCode != 403 || o["code"] != "device_role_not_allowed" {
					t.Fatalf("%s %s with a %s token: %d %v", c[0], c[1], d.resp["role"], r.StatusCode, o)
				}
			}
		}
		// Nothing was written by the refused pushes.
		if n := w.countRows(t, `select count(*) from sync_receipts where device_id = any(array['`+cust.id.String()+`','`+queue.id.String()+`']::uuid[])`); n != 0 {
			t.Fatalf("%d receipts from display devices", n)
		}
	})

	t.Run("each feed is for its own role", func(t *testing.T) {
		state := `{"phase":"cart","lines":[{"name":"Kopi","qty":"2","total":30000}],"subtotal":30000,"discount":0,"extra":0,"total":30000}`
		// Only a cashier publishes; only the customer display says hello; only the queue screen (and a till) reads the board.
		for _, d := range []roleDevice{cust, queue, kiosk} {
			if r, o := w.drAs(t, d, "PUT", "/v1/display/state", state); r.StatusCode != 403 {
				t.Fatalf("%v published: %d %v", d.resp["role"], r.StatusCode, o)
			}
		}
		for _, d := range []roleDevice{cashier, queue, kiosk} {
			if r, _ := w.drAs(t, d, "POST", "/v1/display/hello", ""); r.StatusCode != 403 {
				t.Fatalf("hello from %v: %d", d.resp["role"], r.StatusCode)
			}
		}
		for _, d := range []roleDevice{cust, kiosk} {
			if r, _ := w.drAs(t, d, "GET", "/v1/queue", ""); r.StatusCode != 403 {
				t.Fatalf("queue board for %v: %d", d.resp["role"], r.StatusCode)
			}
		}
		if r, o := w.drAs(t, cashier, "PUT", "/v1/display/state", state); r.StatusCode != 200 || o["displays"] != float64(1) {
			t.Fatalf("cashier publish: %d %v", r.StatusCode, o)
		}
		if r, _ := w.drAs(t, cust, "POST", "/v1/display/hello", ""); r.StatusCode != 204 {
			t.Fatalf("hello: %d", r.StatusCode)
		}
		for _, bad := range []string{
			`{"phase":"party"}`,
			`{"phase":"qris"}`, // a QR is needed
			`{"phase":"cart","total":-5}`,
			`{"phase":"cart","lines":[{"name":"` + strings.Repeat("x", 61) + `","qty":"1","total":1}]}`,
			`{"phase":"qris","qris":"` + strings.Repeat("q", 1501) + `"}`,
		} {
			if r, o := w.drAs(t, cashier, "PUT", "/v1/display/state", bad); r.StatusCode != 422 {
				t.Fatalf("%s accepted: %d %v", bad, r.StatusCode, o)
			}
		}
	})

	t.Run("the kiosk syncs only the menu and one mutation, never a cost", func(t *testing.T) {

		seen := map[string]int{}
		var token string
		for {
			path := "/v1/sync/bootstrap"
			if token != "" {
				path += "?page_token=" + token
			}
			r, o := w.drAs(t, kiosk, "GET", path, "")
			if r.StatusCode != 200 {
				t.Fatalf("kiosk bootstrap: %d %v", r.StatusCode, o)
			}
			for _, e := range o["entities"].([]any) {
				m := e.(map[string]any)
				seen[m["entity"].(string)]++
				if m["entity"] == "product" && strings.Contains(drJSON(m["data"]), `"cost"`) {
					t.Fatalf("a cost price reached the kiosk: %v", m["data"])
				}
			}
			_ = o["cursor"]
			token, _ = o["next_page_token"].(string)
			if token == "" {
				break
			}
		}
		allowed := map[string]bool{"category": true, "product": true, "modifier_group": true, "settings": true, "business_module": true}
		for e := range seen {
			if !allowed[e] {
				t.Fatalf("the kiosk got entity %q", e)
			}
		}
		if seen["product"] == 0 && seen["settings"] == 0 {
			t.Fatalf("the kiosk got nothing: %v", seen)
		}
		// P1 of the review: no staff rows (PIN hashes) for a kiosk, by bootstrap or by pull.
		if seen["staff"] != 0 {
			t.Fatalf("the kiosk bootstrap carried %d staff rows", seen["staff"])
		}
		w.execIn(t, w.biz, `insert into change_log (business_id, outlet_id, entity, entity_id, op) values ($1, null, 'staff', gen_random_uuid(), 'upsert')`, w.biz)
		// A change of a till-only entity is not shown to the kiosk by pull either.
		w.execIn(t, w.biz, `insert into change_log (business_id, outlet_id, entity, entity_id, op) values ($1, null, 'customer', gen_random_uuid(), 'upsert')`, w.biz)
		r, o := w.drAs(t, kiosk, "GET", "/v1/sync/pull?cursor=0", "")
		if r.StatusCode != 200 {
			t.Fatalf("pull: %d %v", r.StatusCode, o)
		}
		for _, c := range o["changes"].([]any) {
			if e := c.(map[string]any)["entity"].(string); !allowed[e] {
				t.Fatalf("the kiosk pulled entity %q", e)
			}
		}

		// It may push a heartbeat and its order, nothing else; the till may not push a kiosk order.
		out := w.drPush(t, kiosk, 1, "order.complete", uuid.New(), `{}`)
		if out["result"] != "rejected" || out["code"] != "role_not_allowed" {
			t.Fatalf("kiosk pushed a sale: %v", out)
		}
		out = w.drPush(t, kiosk, 2, "queue.update", uuid.New(), `{}`)
		if out["code"] != "role_not_allowed" {
			t.Fatalf("kiosk updated the queue: %v", out)
		}
		out = w.drPush(t, cashier, 1, "kiosk.order.submit", uuid.New(), `{}`)
		if out["code"] != "role_not_allowed" {
			t.Fatalf("the till pushed a kiosk order: %v", out)
		}
	})

	t.Run("a kiosk order waits in the QR inbox for the cashier, priced by the server", func(t *testing.T) {
		variant, price := w.drVariant(t)
		order := uuid.Must(uuid.NewV7())
		body := `{"id":"` + order.String() + `","label":"K3-005","customer_name":"Sari","lines":[{"variant_id":"` + variant.String() + `","qty":2,"unit_price":1}]}`
		// While the module is off the kiosk is refused.
		out := w.drPush(t, kiosk, 10, "kiosk.order.submit", kiosk.id, body)
		if out["result"] != "rejected" || out["code"] != "module_not_active" {
			t.Fatalf("module off: %v", out)
		}
		for _, k := range []string{"fnb.tables", "fnb.qr_order"} {
			r, o := owner.send("POST", "/v1/modules/"+k+"/enable", "", "X-Business-Id", w.biz.String(), "X-CSRF-Token", owner.csrf)
			if r.StatusCode != 200 {
				t.Fatalf("enable %s: %d %v", k, r.StatusCode, o)
			}
		}
		out = w.drPush(t, kiosk, 11, "kiosk.order.submit", kiosk.id, strings.Replace(body, `"id":"`+order.String(), `"id":"`+uuid.NewString(), 1))
		if out["result"] != "applied" {
			t.Fatalf("kiosk order: %v", out)
		}
		var subtotal int64
		var table *uuid.UUID
		var source string
		if err := w.d.Owner.QueryRow(context.Background(), `select subtotal, table_id, source from fnb_qr_orders where business_id = $1 and kiosk_device_id = $2`,
			w.biz, kiosk.id).Scan(&subtotal, &table, &source); err != nil {
			t.Fatal(err)
		}
		if subtotal != 2*price || table != nil || source != "kiosk" {
			t.Fatalf("subtotal %d (want %d), table %v, source %s", subtotal, 2*price, table, source)
		}
		// A resend is one order, a bad line is refused for good.
		id := uuid.Must(uuid.NewV7())
		b2 := `{"id":"` + id.String() + `","lines":[{"variant_id":"` + variant.String() + `","qty":1}]}`
		w.drPush(t, kiosk, 12, "kiosk.order.submit", kiosk.id, b2)
		w.drPush(t, kiosk, 13, "kiosk.order.submit", kiosk.id, b2)
		if n := w.countRows(t, `select count(*) from fnb_qr_orders where id = '`+id.String()+`'`); n != 1 {
			t.Fatalf("a resend made %d orders", n)
		}
		out = w.drPush(t, kiosk, 14, "kiosk.order.submit", kiosk.id, `{"id":"`+uuid.NewString()+`","lines":[{"variant_id":"`+uuid.NewString()+`","qty":1}]}`)
		if out["result"] != "rejected" || out["code"] != "unknown_item" {
			t.Fatalf("unknown item: %v", out)
		}
		// The till pulls it: no table, a label the cashier recognises.
		r, o := w.drAs(t, cashier, "GET", "/v1/sync/pull?cursor=0&limit=500", "")
		if r.StatusCode != 200 {
			t.Fatalf("cashier pull: %d %v", r.StatusCode, o)
		}
		found := false
		for _, c := range o["changes"].([]any) {
			m := c.(map[string]any)
			if m["entity"] != "fnb_qr_order" || m["op"] != "upsert" {
				continue
			}
			d := m["data"].(map[string]any)
			if d["table_id"] == nil && d["table_name"] == "Kiosk K3-005" {
				found = true
			}
		}
		if !found {
			t.Fatalf("the cashier did not get the kiosk order: %v", o["changes"])
		}
	})

	t.Run("the queue board: preparing, called, taken", func(t *testing.T) {
		var orderID uuid.UUID
		if err := w.d.Owner.QueryRow(context.Background(), `select id from orders where business_id = $1 order by id limit 1`, w.biz).Scan(&orderID); err != nil {
			t.Fatal(err)
		}
		w.execIn(t, w.biz, `update orders set status = 'paid', outlet_id = $2, created_at = now(), number = 'KMG-K1-261206-0042' where id = $1`, orderID, outlet)
		var actor uuid.UUID
		if err := w.d.Owner.QueryRow(context.Background(), `select id from memberships where business_id = $1 order by id limit 1`, w.biz).Scan(&actor); err != nil {
			t.Fatal(err)
		}
		board := func() (prep, ready []string) {
			r, o := w.drAs(t, queue, "GET", "/v1/queue", "")
			if r.StatusCode != 200 {
				t.Fatalf("board: %d %v", r.StatusCode, o)
			}
			for _, e := range o["preparing"].([]any) {
				prep = append(prep, e.(map[string]any)["number"].(string))
			}
			for _, e := range o["ready"].([]any) {
				ready = append(ready, e.(map[string]any)["number"].(string))
			}
			// Only numbers: nothing about the order, the customer or money.
			for _, e := range append(o["preparing"].([]any), o["ready"].([]any)...) {
				if len(e.(map[string]any)) != 2 {
					t.Fatalf("an entry shows more than a number: %v", e)
				}
			}
			return
		}
		prep, ready := board()
		if !drHas(prep, "K1-0042") || drHas(ready, "K1-0042") {
			t.Fatalf("a paid order is being prepared: %v %v", prep, ready)
		}
		call := func(seq int64, status string) map[string]any {
			return w.drPushAs(t, cashier, seq, "queue.update", actor, `{"event_id":"`+uuid.Must(uuid.NewV7()).String()+`","order_id":"`+orderID.String()+`","status":"`+status+`"}`)
		}
		if out := call(20, "ready"); out["result"] != "applied" {
			t.Fatalf("call: %v", out)
		}
		prep, ready = board()
		if drHas(prep, "K1-0042") || !drHas(ready, "K1-0042") {
			t.Fatalf("called: %v %v", prep, ready)
		}
		if out := call(21, "done"); out["result"] != "applied" {
			t.Fatalf("done: %v", out)
		}
		prep, ready = board()
		if drHas(prep, "K1-0042") || drHas(ready, "K1-0042") {
			t.Fatalf("taken order is still on the board: %v %v", prep, ready)
		}
		// An invalid status and an order of nobody are refused, and the kiosk may not call.
		if out := call(22, "eaten"); out["code"] != "invalid_payload" {
			t.Fatalf("bad status: %v", out)
		}
		out := w.drPushAs(t, cashier, 23, "queue.update", actor, `{"event_id":"`+uuid.NewString()+`","order_id":"`+uuid.NewString()+`","status":"ready"}`)
		if out["code"] != "unknown_order" {
			t.Fatalf("unknown order: %v", out)
		}
		// Another business's order is invisible (RLS): its id is unknown to this device.
		var foreign uuid.UUID
		if err := w.d.Owner.QueryRow(context.Background(), `select id from orders where business_id = $1 limit 1`, w.other).Scan(&foreign); err == nil {
			out = w.drPushAs(t, cashier, 24, "queue.update", actor, `{"event_id":"`+uuid.NewString()+`","order_id":"`+foreign.String()+`","status":"ready"}`)
			if out["code"] != "unknown_order" {
				t.Fatalf("foreign order: %v", out)
			}
		}
	})

	t.Run("the display feed reaches the customer display of the outlet and no one else", func(t *testing.T) {
		stream := func(d roleDevice) (<-chan string, func()) {
			ctx, cancel := context.WithCancel(context.Background())
			req, _ := http.NewRequestWithContext(ctx, "GET", w.srv.URL+"/v1/stream", nil)
			req.Header.Set("Authorization", "Bearer "+d.token)
			resp, err := http.DefaultClient.Do(req)
			if err != nil || resp.StatusCode != 200 {
				cancel()
				t.Fatalf("stream: %v %v", err, resp)
			}
			lines := make(chan string, 64)
			go func() {
				defer resp.Body.Close()
				sc := bufio.NewScanner(resp.Body)
				for sc.Scan() {
					lines <- sc.Text()
				}
				close(lines)
			}()
			// Wait for the ready event so the subscription exists before anything is published.
			drWait(t, lines, "event: ready")
			return lines, cancel
		}
		custLines, stopCust := stream(cust)
		defer stopCust()
		cashLines, stopCash := stream(cashier)
		defer stopCash()
		queueLines, stopQueue := stream(queue)
		defer stopQueue()

		w.devices.ResetDisplayGaps()       // the earlier subtests said hello and published already
		time.Sleep(150 * time.Millisecond) // the earlier subtests published too: the gap per device is 100 ms
		state := `{"phase":"qris","qris":"00020101021226...","total":45000,"subtotal":45000}`
		if r, o := w.drAs(t, cashier, "PUT", "/v1/display/state", state); r.StatusCode != 200 || o["displays"] != float64(1) {
			t.Fatalf("publish: %d %v", r.StatusCode, o)
		}
		got := drWait(t, custLines, "event: display.state")
		data := drWait(t, custLines, "data: ")
		if !strings.Contains(data, `"total":45000`) || !strings.Contains(data, `"cashier_device_id"`) {
			t.Fatalf("display data %s (after %s)", data, got)
		}
		// The cashier and the queue screen never get the cart; the cashier gets the hello.
		if r, _ := w.drAs(t, cust, "POST", "/v1/display/hello", ""); r.StatusCode != 204 {
			t.Fatalf("hello: %d", r.StatusCode)
		}
		drWait(t, cashLines, "event: display.hello")
		drNone(t, cashLines, "display.state")
		drNone(t, queueLines, "display.")
		// A second hello inside ten seconds is answered but does not reach the tills again (review p2).
		if r, _ := w.drAs(t, cust, "POST", "/v1/display/hello", ""); r.StatusCode != 204 {
			t.Fatalf("second hello: %d", r.StatusCode)
		}
		drNone(t, cashLines, "display.hello")
		// Publishing faster than every 100 ms is refused with 429 (review p2).
		w.drAs(t, cashier, "PUT", "/v1/display/state", state)
		if r, _ := w.drAs(t, cashier, "PUT", "/v1/display/state", state); r.StatusCode != 429 {
			t.Fatalf("a burst of publishes: %d", r.StatusCode)
		}
		time.Sleep(150 * time.Millisecond)
		// A state heavy with `&` is measured the way it travels: it is refused when it cannot, never lost silently (p3).
		big := strings.Repeat("&", 60)
		lines := make([]string, 0, 15)
		for i := 0; i < 15; i++ {
			lines = append(lines, `{"name":"`+big+`","qty":"1","total":1000}`)
		}
		heavy := `{"phase":"cart","lines":[` + strings.Join(lines, ",") + `],"total":15000,"subtotal":15000}`
		if r, _ := w.drAs(t, cashier, "PUT", "/v1/display/state", heavy); r.StatusCode != 413 && r.StatusCode != 200 {
			t.Fatalf("heavy state: %d", r.StatusCode)
		}
		// Nothing was stored: no table holds the cart.
		if n := w.countRows(t, `select count(*) from change_log where entity like 'display%'`); n != 0 {
			t.Fatalf("the display feed left %d change_log rows", n)
		}
		// Revoking the display ends its open stream at once (review: no carts for a revoked screen).
		r, o := owner.send("POST", "/v1/devices/"+cust.id.String()+"/revoke", "", "X-Business-Id", w.biz.String(), "X-CSRF-Token", owner.csrf)
		if r.StatusCode != 204 {
			t.Fatalf("revoke: %d %v", r.StatusCode, o)
		}
		drWait(t, custLines, "event: bye")
	})

	t.Run("review fixes: exit pin, label, rate limit, id clash, role cap", func(t *testing.T) {
		post := func(body string) (*http.Response, map[string]any) {
			return owner.send("POST", "/v1/devices/pairing-codes", body, "X-Business-Id", w.biz.String(), "X-CSRF-Token", owner.csrf)
		}
		base := `{"outlet_id":"` + outlet.String() + `"`
		for name, body := range map[string]string{
			"kiosk without a pin": base + `,"role":"kiosk"}`,
			"short pin":           base + `,"role":"kiosk","exit_pin":"1234"}`,
			"letters":             base + `,"role":"kiosk","exit_pin":"12ab56"}`,
			"pin for a display":   base + `,"role":"customer_display","exit_pin":"246810"}`,
		} {
			if r, o := post(body); r.StatusCode != 422 {
				t.Fatalf("%s: %d %v", name, r.StatusCode, o)
			}
		}
		// The hash goes to the kiosk, once, and is no PIN; no other role gets one.
		hash, _ := kiosk.resp["exit_pin_hash"].(string)
		if !strings.HasPrefix(hash, "$argon2id$") || strings.Contains(hash, "246810") {
			t.Fatalf("exit_pin_hash %q", hash)
		}
		if cust.resp["exit_pin_hash"] != nil || queue.resp["exit_pin_hash"] != nil {
			t.Fatal("a display got an exit pin hash")
		}
		// No second copy stays in the pairing code row once the code is used (review m7).
		var left int
		if err := w.d.Owner.QueryRow(context.Background(), `select count(*) from device_pairing_codes where business_id = $1 and used_at is not null and exit_pin_hash is not null`, w.biz).Scan(&left); err != nil || left != 0 {
			t.Fatalf("used codes still holding an exit pin hash: %d %v", left, err)
		}
		// A second kiosk: label shape, rate limit, id clash.
		k2 := w.drPair(t, owner, outlet, "kiosk", "203.0.113.9")
		variant, _ := w.drVariant(t)
		line := `"lines":[{"variant_id":"` + variant.String() + `","qty":1}]`
		submit := func(seq int64, id uuid.UUID, label string) map[string]any {
			return w.drPush(t, k2, seq, "kiosk.order.submit", k2.id, `{"id":"`+id.String()+`","label":"`+label+`",`+line+`}`)
		}
		if out := submit(1, uuid.Must(uuid.NewV7()), "<script>"); out["code"] != "invalid_payload" {
			t.Fatalf("a label that is not K3-005: %v", out)
		}
		first := uuid.Must(uuid.NewV7())
		for i := int64(0); i < 5; i++ {
			id := uuid.Must(uuid.NewV7())
			if i == 0 {
				id = first
			}
			if out := submit(2+i, id, "K9-00"+drItoa(i+1)); out["result"] == "rejected" {
				t.Fatalf("order %d refused: %v", i, out)
			}
		}
		if out := submit(7, uuid.Must(uuid.NewV7()), "K9-006"); out["code"] != "kiosk_rate_limited" {
			t.Fatalf("the sixth order in a minute: %v", out)
		}
		// A resend of an order already sent is a success even past the limit; another kiosk's id is a clash.
		if out := submit(8, first, "K9-001"); out["result"] == "rejected" {
			t.Fatalf("resend refused: %v", out)
		}
		if out := w.drPush(t, kiosk, 90, "kiosk.order.submit", kiosk.id, `{"id":"`+first.String()+`","label":"K3-099",`+line+`}`); out["code"] != "invalid_payload" {
			t.Fatalf("another kiosk's id: %v", out)
		}
		// The cap per role per outlet: open codes count too.
		var refused bool
		for i := 0; i < 12; i++ {
			if r, o := post(base + `,"role":"queue_display"}`); r.StatusCode == 422 && o["code"] == "device_role_limit" {
				refused = true
				break
			}
		}
		if !refused {
			t.Fatal("no cap on devices of one role per outlet")
		}
	})
}

func drHas(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func drJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

// drWait reads lines until one starts with prefix (or 5 seconds pass) and returns it.
func drWait(t *testing.T, ch <-chan string, prefix string) string {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case l, ok := <-ch:
			if !ok {
				t.Fatalf("stream ended while waiting for %q", prefix)
			}
			if strings.HasPrefix(l, prefix) {
				return l
			}
		case <-deadline:
			t.Fatalf("no %q within 5s", prefix)
		}
	}
}

// drNone drains what arrives in the next 300 ms and fails if a line contains needle.
func drNone(t *testing.T, ch <-chan string, needle string) {
	t.Helper()
	deadline := time.After(300 * time.Millisecond)
	for {
		select {
		case l, ok := <-ch:
			if !ok {
				return
			}
			if strings.Contains(l, needle) {
				t.Fatalf("unexpected %q", l)
			}
		case <-deadline:
			return
		}
	}
}

// push sends one mutation as a device and returns its result. The actor is the device itself unless pushAs says otherwise.
func (w *authWorld) drPush(t *testing.T, d roleDevice, seq int64, typ string, actor uuid.UUID, payload string) map[string]any {
	t.Helper()
	if d.id != uuid.Nil && actor == uuid.Nil {
		actor = d.id
	}
	return w.drPushAs(t, d, seq, typ, actor, payload)
}

func (w *authWorld) drPushAs(t *testing.T, d roleDevice, seq int64, typ string, actor uuid.UUID, payload string) map[string]any {
	t.Helper()
	if actor == uuid.Nil {
		actor = uuid.New()
	}
	body := `{"mutations":[{"mutation_id":"` + uuid.Must(uuid.NewV7()).String() + `","device_seq":` + drItoa(seq) + `,"type":"` + typ + `","created_at":"` +
		w.clk.t.Format(time.RFC3339) + `","actor_id":"` + actor.String() + `","payload":` + payload + `}]}`
	r, o := w.drAs(t, d, "POST", "/v1/sync/push", body)
	if r.StatusCode != 200 {
		t.Fatalf("push %s: %d %v", typ, r.StatusCode, o)
	}
	return o["results"].([]any)[0].(map[string]any)
}

func drItoa(n int64) string { b, _ := json.Marshal(n); return string(b) }

// kioskVariant makes a product the kiosk can order and returns its default variant and price.
func (w *authWorld) drVariant(t *testing.T) (uuid.UUID, int64) {
	t.Helper()
	product, variant := uuid.New(), uuid.New()
	w.execIn(t, w.biz, `insert into products (id, business_id, name) values ($1, $2, 'Kopi Kios')`, product, w.biz)
	w.execIn(t, w.biz, `insert into product_variants (id, business_id, product_id, is_default, sku, price, cost) values ($1, $2, $3, true, 'KK-' || substr(($1::uuid)::text, 1, 8), 12500, 5000)`, variant, w.biz, product)
	return variant, 12500
}

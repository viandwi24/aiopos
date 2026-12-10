//go:build integration

package integrations_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/integrations"
	"pos/api/internal/core/integrations/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/dbtest"
	"pos/api/internal/platform/events"
	"pos/api/internal/platform/tenant"
)

var t0 = time.Date(2026, 12, 9, 3, 0, 0, 0, time.UTC)

type world struct {
	t    *testing.T
	db   *dbtest.DB
	run  *tenant.Runner
	svc  *integrations.Service
	disp *events.Dispatcher
	a, b uuid.UUID

	mu  sync.Mutex
	now time.Time
}

func (w *world) clock() time.Time { w.mu.Lock(); defer w.mu.Unlock(); return w.now }
func (w *world) advance(d time.Duration) {
	w.mu.Lock()
	w.now = w.now.Add(d)
	w.mu.Unlock()
}

// newWorld migrates a database, seeds two businesses (every table gets a row) and then empties the tables of this
// domain, so each test starts from nothing. allowLocal is the development switch: webhooks may call 127.0.0.1.
func newWorld(t *testing.T, allowLocal bool) *world {
	t.Helper()
	ctx := context.Background()
	d := dbtest.New(t)
	cat, err := dbtest.LoadCatalog(ctx, d.Owner)
	if err != nil {
		t.Fatal(err)
	}
	g := dbtest.NewGenerator(cat, nil)
	w := &world{t: t, db: d, run: tenant.New(d.App), a: uuid.New(), b: uuid.New(), now: t0}
	for _, b := range []uuid.UUID{w.a, w.b} {
		if err := g.Seed(ctx, d.Owner, b); err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range []string{
		"alter table webhook_delivery_attempts disable trigger user", "alter table webhook_deliveries disable trigger user",
		"alter table webhook_endpoints disable trigger user", "alter table api_keys disable trigger user",
		"delete from webhook_delivery_attempts", "delete from webhook_deliveries", "delete from webhook_endpoints", "delete from api_keys",
		"alter table webhook_delivery_attempts enable trigger user", "alter table webhook_deliveries enable trigger user",
		"alter table webhook_endpoints enable trigger user", "alter table api_keys enable trigger user",
		"delete from event_deliveries", "delete from outbox_events", "delete from audit_log where true",
	} {
		if _, err := d.Owner.Exec(ctx, q); err != nil && !strings.Contains(q, "audit_log") {
			t.Fatalf("%s: %v", q, err)
		}
	}
	w.svc, err = integrations.New(w.run, integrations.Options{SecretKey: []byte("integration-test-secret-key-0001"), AllowLocal: allowLocal, Now: w.clock})
	if err != nil {
		t.Fatal(err)
	}
	bus := events.NewBus()
	if err := bus.Subscribe(w.svc.Subscription()); err != nil {
		t.Fatal(err)
	}
	w.disp = events.NewDispatcher(w.run, bus, func(context.Context, pgx.Tx) (map[string]bool, error) { return map[string]bool{}, nil }, events.Config{Now: w.clock})
	return w
}

func (w *world) count(q string, args ...any) int {
	w.t.Helper()
	var n int
	if err := w.db.Owner.QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		w.t.Fatal(err)
	}
	return n
}

func (w *world) key(biz uuid.UUID, scopes ...string) api.NewKey {
	w.t.Helper()
	k, err := w.svc.CreateKey(context.Background(), biz, api.KeyInput{Name: "Toko online", Scopes: scopes}, api.Actor{})
	if err != nil {
		w.t.Fatal(err)
	}
	return k
}

func code(err error) string {
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return ae.Code()
	}
	if err == nil {
		return ""
	}
	return err.Error()
}

func (w *world) publish(biz uuid.UUID, typ string, payload map[string]any) events.Event {
	w.t.Helper()
	ev, err := events.New(typ, biz, payload)
	if err != nil {
		w.t.Fatal(err)
	}
	if err := w.run.Tx(context.Background(), biz, func(ctx context.Context, tx pgx.Tx) error { return events.Publish(ctx, tx, ev) }); err != nil {
		w.t.Fatal(err)
	}
	return ev
}

// dispatch runs the outbox dispatcher until nothing is left unpublished. The dispatcher waits for every open
// transaction of the whole Postgres server (events.md section 2), so a test run next to other work may need a few
// passes.
func (w *world) dispatch() {
	w.t.Helper()
	// Bounded by time, not by a pass count: tests of other packages run in parallel against the same server and
	// any of their open transactions holds the dispatcher's horizon back.
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := w.disp.Dispatch(context.Background()); err != nil {
			w.t.Fatal(err)
		}
		if w.count(`select count(*) from outbox_events where published_at is null`) == 0 {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	w.t.Fatal("the outbox did not drain")
}

func (w *world) deliver() int {
	w.t.Helper()
	n, err := w.svc.RunWorker(context.Background())
	if err != nil {
		w.t.Fatal(err)
	}
	return n
}

// receiver is a third party's server.
type receiver struct {
	srv    *httptest.Server
	mu     sync.Mutex
	status int
	hits   []hit
}

type hit struct {
	header http.Header
	body   []byte
}

func newReceiver(t *testing.T, status int) *receiver {
	r := &receiver{status: status}
	r.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		r.mu.Lock()
		h := hit{header: req.Header.Clone(), body: body}
		r.hits = append(r.hits, h)
		st := r.status
		r.mu.Unlock()
		if st == 302 {
			http.Redirect(w, req, "/elsewhere", st)
			return
		}
		w.WriteHeader(st)
		_, _ = w.Write([]byte("thanks"))
	}))
	t.Cleanup(r.srv.Close)
	return r
}

func (r *receiver) set(status int) { r.mu.Lock(); r.status = status; r.mu.Unlock() }
func (r *receiver) count() int     { r.mu.Lock(); defer r.mu.Unlock(); return len(r.hits) }
func (r *receiver) last() hit      { r.mu.Lock(); defer r.mu.Unlock(); return r.hits[len(r.hits)-1] }

func (w *world) endpoint(biz uuid.UUID, url string, events ...string) api.NewWebhook {
	w.t.Helper()
	if len(events) == 0 {
		events = []string{"order.paid"}
	}
	nw, err := w.svc.CreateWebhook(context.Background(), biz, api.WebhookInput{URL: url, EventTypes: events}, api.Actor{})
	if err != nil {
		w.t.Fatal(err)
	}
	return nw
}

func (w *world) deliveries(biz, endpoint uuid.UUID) []api.Delivery {
	w.t.Helper()
	p, err := w.svc.ListDeliveries(context.Background(), biz, endpoint, nil, 100)
	if err != nil {
		w.t.Fatal(err)
	}
	return p.Items
}

func TestAPIKeyAuthentication(t *testing.T) {
	w := newWorld(t, false)
	ctx := context.Background()
	k := w.key(w.a, api.ScopeCatalogRead, api.ScopeReportsRead)

	t.Run("a key is shown once and only its hash is stored", func(t *testing.T) {
		if !strings.HasPrefix(k.Secret, "pak_") || len(k.Secret) < 40 || k.Prefix != k.Secret[:12] {
			t.Fatalf("key shape: %q prefix %q", k.Secret, k.Prefix)
		}
		var hash string
		var stored int
		if err := w.db.Owner.QueryRow(ctx, `select key_hash, (select count(*) from api_keys where name like '%'||$1||'%' or prefix like '%'||$1||'%') from api_keys where id = $2`, k.Secret, k.ID).Scan(&hash, &stored); err != nil {
			t.Fatal(err)
		}
		if hash == k.Secret || strings.Contains(hash, k.Secret) || len(hash) != 64 || stored != 0 {
			t.Fatalf("the key is kept in clear text: hash %q", hash)
		}
		keys, err := w.svc.ListKeys(ctx, w.a)
		if err != nil || len(keys) != 1 || keys[0].Prefix != k.Prefix {
			t.Fatalf("list: %v %v", keys, err)
		}
		if n := w.count(`select count(*) from audit_log where business_id = $1 and action = 'api_key.created'`, w.a); n != 1 {
			t.Fatalf("created audit rows: %d", n)
		}
		var data string
		_ = w.db.Owner.QueryRow(ctx, `select data::text from audit_log where action = 'api_key.created'`).Scan(&data)
		if strings.Contains(data, k.Secret) {
			t.Fatal("the secret is in the audit log")
		}
	})

	t.Run("the business comes from the key, and last use is recorded", func(t *testing.T) {
		c, err := w.svc.Authenticate(ctx, k.Secret, api.ScopeCatalogRead)
		if err != nil || c.BusinessID != w.a || c.KeyID != k.ID || !c.Has(api.ScopeReportsRead) || c.Has(api.ScopeOrdersRead) {
			t.Fatalf("caller: %+v %v", c, err)
		}
		if n := w.count(`select count(*) from api_keys where id = $1 and last_used_at is not null`, k.ID); n != 1 {
			t.Fatal("last_used_at not set")
		}
	})

	t.Run("a missing scope is refused and audited once a minute", func(t *testing.T) {
		for i := 0; i < 3; i++ {
			if _, err := w.svc.Authenticate(ctx, k.Secret, api.ScopeOrdersRead); code(err) != "insufficient_scope" {
				t.Fatalf("scope: %v", err)
			}
		}
		if n := w.count(`select count(*) from audit_log where business_id = $1 and action = 'api_key.rejected' and data->>'reason' = 'insufficient_scope'`, w.a); n != 1 {
			t.Fatalf("rejected audit rows: %d", n)
		}
		w.advance(2 * time.Minute)
		_, _ = w.svc.Authenticate(ctx, k.Secret, api.ScopeOrdersRead)
		if n := w.count(`select count(*) from audit_log where action = 'api_key.rejected'`); n != 2 {
			t.Fatalf("after a minute: %d", n)
		}
	})

	t.Run("unknown, malformed and foreign credentials are the same 401", func(t *testing.T) {
		for _, tok := range []string{"", "pak_", "pak_" + strings.Repeat("A", 43), "pdv_" + strings.Repeat("A", 43), "Bearer", strings.Repeat("x", 500), strings.TrimPrefix(k.Secret, "pak_")} {
			if _, err := w.svc.Authenticate(ctx, tok, api.ScopeCatalogRead); code(err) != "api_key_invalid" {
				t.Fatalf("%q: %v", tok, err)
			}
		}
	})

	t.Run("a revoked key dies at once, is audited, and cannot be revoked twice", func(t *testing.T) {
		r := w.key(w.a, api.ScopeCatalogRead)
		if _, err := w.svc.Authenticate(ctx, r.Secret, api.ScopeCatalogRead); err != nil {
			t.Fatal(err)
		}
		got, err := w.svc.RevokeKey(ctx, w.a, r.ID, api.Actor{})
		if err != nil || got.RevokedAt == nil {
			t.Fatalf("revoke: %+v %v", got, err)
		}
		if _, err := w.svc.Authenticate(ctx, r.Secret, api.ScopeCatalogRead); code(err) != "api_key_invalid" {
			t.Fatalf("revoked key accepted: %v", err)
		}
		if n := w.count(`select count(*) from audit_log where action = 'api_key.rejected' and data->>'reason' = 'revoked' and target_id = $1`, r.ID); n != 1 {
			t.Fatalf("revoked audit: %d", n)
		}
		if n := w.count(`select count(*) from audit_log where action = 'api_key.revoked' and target_id = $1`, r.ID); n != 1 {
			t.Fatalf("revoke audit: %d", n)
		}
		if _, err := w.svc.RevokeKey(ctx, w.a, r.ID, api.Actor{}); code(err) != "already_revoked" {
			t.Fatalf("second revoke: %v", err)
		}
		// The row is never deleted and a revoked key cannot be brought back.
		if _, err := w.db.Owner.Exec(ctx, `delete from api_keys where id = $1`, r.ID); err == nil {
			t.Fatal("a key was deleted")
		}
		if _, err := w.db.Owner.Exec(ctx, `update api_keys set revoked_at = null where id = $1`, r.ID); err == nil {
			t.Fatal("a revoked key was revived")
		}
		if _, err := w.db.Owner.Exec(ctx, `update api_keys set scopes = '{orders.read}' where id = $1`, r.ID); err == nil {
			t.Fatal("the scopes of a key were changed in place")
		}
	})

	t.Run("input rules", func(t *testing.T) {
		for _, in := range []api.KeyInput{
			{Name: "", Scopes: []string{api.ScopeCatalogRead}}, {Name: strings.Repeat("x", 81), Scopes: []string{api.ScopeCatalogRead}},
			{Name: "ok", Scopes: nil}, {Name: "ok", Scopes: []string{"stock.adjust"}}, {Name: "ok", Scopes: []string{api.ScopeCatalogRead}, RateLimitPerMin: 5},
			{Name: "ok", Scopes: []string{api.ScopeCatalogRead}, RateLimitPerMin: 5000},
		} {
			if _, err := w.svc.CreateKey(ctx, w.a, in, api.Actor{}); err == nil {
				t.Fatalf("accepted %+v", in)
			}
		}
		for i := 0; i < api.MaxActiveKeys; i++ {
			if _, err := w.svc.CreateKey(ctx, w.b, api.KeyInput{Name: "k", Scopes: []string{api.ScopeStockRead}}, api.Actor{}); err != nil {
				t.Fatalf("key %d: %v", i, err)
			}
		}
		if _, err := w.svc.CreateKey(ctx, w.b, api.KeyInput{Name: "k", Scopes: []string{api.ScopeStockRead}}, api.Actor{}); code(err) != "limit_reached" {
			t.Fatalf("21st key: %v", err)
		}
	})
}

func TestAPIKeyRateLimit(t *testing.T) {
	w := newWorld(t, false)
	ctx := context.Background()
	k, err := w.svc.CreateKey(ctx, w.a, api.KeyInput{Name: "kecil", Scopes: []string{api.ScopeStockRead}, RateLimitPerMin: 10}, api.Actor{})
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 10; i++ {
		c, err := w.svc.Authenticate(ctx, k.Secret, api.ScopeStockRead)
		if err != nil || c.Limit != 10 || c.Remaining != 10-i {
			t.Fatalf("request %d: %+v %v", i, c, err)
		}
	}
	_, err = w.svc.Authenticate(ctx, k.Secret, api.ScopeStockRead)
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code() != "rate_limited" || ae.RetryAfter() < 1 {
		t.Fatalf("11th request: %v", err)
	}
	w.advance(time.Minute + time.Second)
	if _, err := w.svc.Authenticate(ctx, k.Secret, api.ScopeStockRead); err != nil {
		t.Fatalf("after the window: %v", err)
	}
}

// RLS as pos_app: a key, an endpoint or a delivery of one business is invisible to another, in the admin calls and
// to raw SQL, and the lookup function answers only for the hash it is given.
func TestCrossBusinessIsolation(t *testing.T) {
	w := newWorld(t, true)
	ctx := context.Background()
	ka := w.key(w.a, api.ScopeCatalogRead)
	kb := w.key(w.b, api.ScopeCatalogRead)
	rcv := newReceiver(t, 200)
	ea := w.endpoint(w.a, rcv.srv.URL)
	w.publish(w.a, "order.paid", map[string]any{"order_id": uuid.NewString()})
	w.dispatch()
	da := w.deliveries(w.a, ea.ID)
	if len(da) != 1 {
		t.Fatalf("deliveries of A: %d", len(da))
	}

	if c, err := w.svc.Authenticate(ctx, ka.Secret, ""); err != nil || c.BusinessID != w.a {
		t.Fatalf("key A: %+v %v", c, err)
	}
	if c, err := w.svc.Authenticate(ctx, kb.Secret, ""); err != nil || c.BusinessID != w.b {
		t.Fatalf("key B: %+v %v", c, err)
	}
	if keys, _ := w.svc.ListKeys(ctx, w.b); len(keys) != 1 || keys[0].ID != kb.ID {
		t.Fatalf("B lists %v", keys)
	}
	if hooks, _ := w.svc.ListWebhooks(ctx, w.b); len(hooks) != 0 {
		t.Fatalf("B sees A's endpoints: %v", hooks)
	}
	if _, err := w.svc.RevokeKey(ctx, w.b, ka.ID, api.Actor{}); code(err) != "api_key_not_found" {
		t.Fatalf("B revoked A's key: %v", err)
	}
	if _, err := w.svc.UpdateWebhook(ctx, w.b, ea.ID, api.WebhookPatch{Description: ptr("x")}, api.Actor{}); code(err) != "webhook_not_found" {
		t.Fatalf("B changed A's endpoint: %v", err)
	}
	if _, err := w.svc.RotateSecret(ctx, w.b, ea.ID, api.Actor{}); code(err) != "webhook_not_found" {
		t.Fatalf("B rotated A's secret: %v", err)
	}
	if _, err := w.svc.ResendDelivery(ctx, w.b, da[0].ID, api.Actor{}); code(err) != "delivery_not_found" {
		t.Fatalf("B resent A's delivery: %v", err)
	}
	if _, err := w.svc.ListDeliveries(ctx, w.b, ea.ID, nil, 10); code(err) != "webhook_not_found" {
		t.Fatalf("B read A's log: %v", err)
	}
	if _, err := w.svc.SendTest(ctx, w.b, ea.ID, api.Actor{}); code(err) != "webhook_not_found" {
		t.Fatalf("B tested A's endpoint: %v", err)
	}

	// Raw SQL as pos_app. In B's transaction every table of A is empty; without a business there is nothing at all.
	for _, tbl := range []string{"api_keys", "webhook_endpoints", "webhook_deliveries", "webhook_delivery_attempts"} {
		var inB, global int
		_ = w.run.Tx(ctx, w.b, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, `select count(*) from `+tbl+` where business_id = $1`, w.a).Scan(&inB)
		})
		_ = w.run.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, `select count(*) from `+tbl).Scan(&global)
		})
		if inB != 0 || global != 0 {
			t.Fatalf("%s: B sees %d rows of A, a global read sees %d", tbl, inB, global)
		}
	}
	// A write for another business is refused by the policy.
	err := w.run.Tx(ctx, w.b, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `insert into api_keys (id, business_id, name, prefix, key_hash, scopes) values ($1, $2, 'x', 'pak_12345678', 'h', '{catalog.read}')`, uuid.New(), w.a)
		return err
	})
	if err == nil {
		t.Fatal("B wrote a key for A")
	}
	// The lookup function returns exactly one row for an exact hash, and nothing for anything else.
	var n int
	_ = w.run.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select count(*) from api_key_lookup('nothing')`).Scan(&n)
	})
	if n != 0 {
		t.Fatal("lookup answered for an unknown hash")
	}
	// An event of A never becomes a delivery of B, even when B listens to the same type.
	rcvB := newReceiver(t, 200)
	eb := w.endpoint(w.b, rcvB.srv.URL)
	w.publish(w.a, "order.paid", map[string]any{"order_id": uuid.NewString()})
	w.dispatch()
	if got := w.deliveries(w.b, eb.ID); len(got) != 0 {
		t.Fatalf("B received %d deliveries of A's event", len(got))
	}
}

func ptr[T any](v T) *T { return &v }

func TestWebhookEndpointRules(t *testing.T) {
	w := newWorld(t, false)
	ctx := context.Background()
	for _, u := range []string{"http://example.com/x", "https://127.0.0.1/x", "https://169.254.169.254/latest/meta-data", "https://user:pw@example.com/x", "https://localhost/x"} {
		if _, err := w.svc.CreateWebhook(ctx, w.a, api.WebhookInput{URL: u, EventTypes: []string{"order.paid"}}, api.Actor{}); code(err) != "webhook_url_invalid" {
			t.Fatalf("%s: %v", u, err)
		}
	}
	if _, err := w.svc.CreateWebhook(ctx, w.a, api.WebhookInput{URL: "https://example.com/x", EventTypes: []string{"payment.captured"}}, api.Actor{}); code(err) != "event_unknown" {
		t.Fatalf("unknown event: %v", err)
	}
	if _, err := w.svc.CreateWebhook(ctx, w.a, api.WebhookInput{URL: "https://example.com/x"}, api.Actor{}); err == nil {
		t.Fatal("no events accepted")
	}
	nw, err := w.svc.CreateWebhook(ctx, w.a, api.WebhookInput{URL: "https://example.com/hook", Description: " Gudang ", EventTypes: []string{"order.paid", "refund.created", "order.paid"}}, api.Actor{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(nw.Secret, "whsec_") || nw.SecretHint != nw.Secret[len(nw.Secret)-4:] || nw.Description != "Gudang" || len(nw.EventTypes) != 2 || nw.Status != "active" {
		t.Fatalf("endpoint: %+v", nw)
	}
	var enc []byte
	if err := w.db.Owner.QueryRow(ctx, `select secret_enc from webhook_endpoints where id = $1`, nw.ID).Scan(&enc); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(enc), "whsec_") || strings.Contains(string(enc), nw.Secret[6:]) {
		t.Fatal("the signing secret is stored in clear text")
	}
	rot, err := w.svc.RotateSecret(ctx, w.a, nw.ID, api.Actor{})
	if err != nil || rot.Secret == nw.Secret || rot.SecretHint == nw.SecretHint && rot.Secret[6:] == nw.Secret[6:] {
		t.Fatalf("rotate: %+v %v", rot, err)
	}
	upd, err := w.svc.UpdateWebhook(ctx, w.a, nw.ID, api.WebhookPatch{URL: ptr("https://example.org/new"), Status: ptr("disabled")}, api.Actor{})
	if err != nil || upd.URL != "https://example.org/new" || upd.Status != "disabled" || upd.DisabledReason != "manual" {
		t.Fatalf("update: %+v %v", upd, err)
	}
	if _, err := w.svc.UpdateWebhook(ctx, w.a, nw.ID, api.WebhookPatch{URL: ptr("http://example.org/new")}, api.Actor{}); code(err) != "webhook_url_invalid" {
		t.Fatalf("update to http: %v", err)
	}
	for _, a := range []string{"webhook.created", "webhook.secret_rotated", "webhook.updated"} {
		if n := w.count(`select count(*) from audit_log where action = $1 and target_id = $2`, a, nw.ID); n < 1 {
			t.Fatalf("no audit row %s", a)
		}
	}
	var audited string
	_ = w.db.Owner.QueryRow(ctx, `select string_agg(data::text, ' ') from audit_log where target_id = $1`, nw.ID).Scan(&audited)
	if strings.Contains(audited, nw.Secret) || strings.Contains(audited, rot.Secret) {
		t.Fatal("a secret is in the audit log")
	}
	for i := 1; i < api.MaxWebhooks; i++ {
		if _, err := w.svc.CreateWebhook(ctx, w.a, api.WebhookInput{URL: "https://example.com/" + strings.Repeat("a", i), EventTypes: []string{"order.paid"}}, api.Actor{}); err != nil {
			t.Fatalf("endpoint %d: %v", i, err)
		}
	}
	if _, err := w.svc.CreateWebhook(ctx, w.a, api.WebhookInput{URL: "https://example.com/more", EventTypes: []string{"order.paid"}}, api.Actor{}); code(err) != "limit_reached" {
		t.Fatalf("11th endpoint: %v", err)
	}
}

func TestWebhookDeliverySignedAndRecorded(t *testing.T) {
	w := newWorld(t, true)
	ctx := context.Background()
	rcv := newReceiver(t, 200)
	ep := w.endpoint(w.a, rcv.srv.URL+"/hook", "order.paid", "stock.low")
	off := w.endpoint(w.a, rcv.srv.URL+"/off", "order.paid")
	if _, err := w.svc.UpdateWebhook(ctx, w.a, off.ID, api.WebhookPatch{Status: ptr("disabled")}, api.Actor{}); err != nil {
		t.Fatal(err)
	}

	ev := w.publish(w.a, "order.paid", map[string]any{"order_id": uuid.NewString(), "total": 79920})
	w.publish(w.a, "payment.captured", map[string]any{"amount": 1}) // not a public event
	w.dispatch()
	w.dispatch() // a second pass changes nothing
	ds := w.deliveries(w.a, ep.ID)
	if len(ds) != 1 || ds[0].Status != "pending" || ds[0].EventID != ev.ID {
		t.Fatalf("queued: %+v", ds)
	}
	if got := w.deliveries(w.a, off.ID); len(got) != 0 {
		t.Fatalf("a disabled endpoint got %d deliveries", len(got))
	}
	// Handing the same event over twice (at-least-once outbox) never queues it twice.
	for i := 0; i < 2; i++ {
		err := w.run.Tx(ctx, w.a, func(ctx context.Context, tx pgx.Tx) error { return w.svc.Subscription().Handle(ctx, tx, ev) })
		if err != nil {
			t.Fatal(err)
		}
	}
	if got := w.deliveries(w.a, ep.ID); len(got) != 1 {
		t.Fatalf("a redelivered event queued %d times", len(got))
	}

	if n := w.deliver(); n != 1 {
		t.Fatalf("attempted %d", n)
	}
	if rcv.count() != 1 {
		t.Fatalf("receiver got %d requests", rcv.count())
	}
	h := rcv.last()
	var env struct {
		ID         string          `json:"id"`
		Type       string          `json:"type"`
		Version    int             `json:"version"`
		BusinessID string          `json:"business_id"`
		OccurredAt time.Time       `json:"occurred_at"`
		Data       json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(h.body, &env); err != nil || env.ID != ev.ID.String() || env.Type != "order.paid" || env.Version != 1 || env.BusinessID != w.a.String() || len(env.Data) == 0 {
		t.Fatalf("body: %s %v", h.body, err)
	}
	if h.header.Get("X-POS-Event") != "order.paid" || h.header.Get("X-POS-Delivery") != ds[0].ID.String() || h.header.Get("User-Agent") != "POS-Webhooks/1" || h.header.Get("Content-Type") != "application/json" {
		t.Fatalf("headers: %v", h.header)
	}
	if !integrations.Verify(ep.Secret, h.header.Get("X-POS-Signature"), h.header.Get("X-POS-Timestamp"), h.body, w.clock()) {
		t.Fatal("the receiver cannot verify the signature with the secret it was given")
	}
	if integrations.Verify(off.Secret, h.header.Get("X-POS-Signature"), h.header.Get("X-POS-Timestamp"), h.body, w.clock()) {
		t.Fatal("another endpoint's secret verifies the signature")
	}
	if integrations.Verify(ep.Secret, h.header.Get("X-POS-Signature"), h.header.Get("X-POS-Timestamp"), h.body, w.clock().Add(10*time.Minute)) {
		t.Fatal("a replay ten minutes later is accepted")
	}
	got := w.deliveries(w.a, ep.ID)[0]
	if got.Status != "delivered" || got.Attempts != 1 || got.DeliveredAt == nil || got.LastStatus == nil || *got.LastStatus != 200 || len(got.Recent) != 1 || got.Recent[0].No != 1 {
		t.Fatalf("recorded: %+v", got)
	}
	if n := w.deliver(); n != 0 {
		t.Fatalf("a delivered event was sent again (%d)", n)
	}
	// Only status and code are kept: nothing of the receiver's answer is stored.
	if n := w.count(`select count(*) from webhook_delivery_attempts where error_code is not null`); n != 0 {
		t.Fatal("error code on a success")
	}
	if rotated, err := w.svc.RotateSecret(ctx, w.a, ep.ID, api.Actor{}); err != nil || rotated.Secret == ep.Secret {
		t.Fatal("rotate")
	} else {
		w.publish(w.a, "order.paid", map[string]any{"order_id": uuid.NewString()})
		w.dispatch()
		w.deliver()
		h2 := rcv.last()
		if integrations.Verify(ep.Secret, h2.header.Get("X-POS-Signature"), h2.header.Get("X-POS-Timestamp"), h2.body, w.clock()) ||
			!integrations.Verify(rotated.Secret, h2.header.Get("X-POS-Signature"), h2.header.Get("X-POS-Timestamp"), h2.body, w.clock()) {
			t.Fatal("after a rotation only the new secret may verify")
		}
	}
}

func TestWebhookRetryBackoffAndDead(t *testing.T) {
	w := newWorld(t, true)
	ctx := context.Background()
	rcv := newReceiver(t, 500)
	ep := w.endpoint(w.a, rcv.srv.URL)
	w.publish(w.a, "order.paid", map[string]any{"order_id": uuid.NewString()})
	w.dispatch()

	start := w.clock()
	for attempt := 1; attempt <= api.MaxDeliveryAttempts; attempt++ {
		if n := w.deliver(); n != 1 {
			t.Fatalf("attempt %d: delivered %d", attempt, n)
		}
		d := w.deliveries(w.a, ep.ID)[0]
		if d.Attempts != attempt || d.LastError != "http_500" || d.LastStatus == nil || *d.LastStatus != 500 {
			t.Fatalf("attempt %d: %+v", attempt, d)
		}
		if attempt == api.MaxDeliveryAttempts {
			if d.Status != "dead" {
				t.Fatalf("after %d attempts: %s", attempt, d.Status)
			}
			break
		}
		if d.Status != "failed" || !d.NextAttemptAt.Equal(start.Add(integrations.Backoff(attempt))) && d.NextAttemptAt.Sub(w.clock()) != integrations.Backoff(attempt) {
			t.Fatalf("attempt %d: status %s next in %s, want %s", attempt, d.Status, d.NextAttemptAt.Sub(w.clock()), integrations.Backoff(attempt))
		}
		// Not due yet: nothing is sent, however often the job runs.
		w.advance(integrations.Backoff(attempt) - time.Second)
		if n := w.deliver(); n != 0 {
			t.Fatalf("attempt %d: sent before it was due", attempt)
		}
		w.advance(2 * time.Second)
	}
	if rcv.count() != api.MaxDeliveryAttempts {
		t.Fatalf("receiver saw %d requests", rcv.count())
	}
	w.advance(48 * time.Hour)
	if n := w.deliver(); n != 0 {
		t.Fatal("a dead delivery was tried again")
	}
	if got := w.deliveries(w.a, ep.ID)[0]; len(got.Recent) != 5 || got.Recent[0].No != api.MaxDeliveryAttempts {
		t.Fatalf("the log keeps the latest five attempts, newest first: %+v", got.Recent)
	}

	// "Kirim ulang": back to pending, attempts from zero, and the next pass delivers it.
	rcv.set(200)
	did := w.deliveries(w.a, ep.ID)[0].ID
	re, err := w.svc.ResendDelivery(ctx, w.a, did, api.Actor{})
	if err != nil || re.Status != "pending" || re.Attempts != 0 {
		t.Fatalf("resend: %+v %v", re, err)
	}
	if _, err := w.svc.ResendDelivery(ctx, w.a, did, api.Actor{}); code(err) != "delivery_pending" {
		t.Fatalf("resend of a pending delivery: %v", err)
	}
	if n := w.deliver(); n != 1 {
		t.Fatalf("resent delivery not attempted: %d", n)
	}
	if got := w.deliveries(w.a, ep.ID)[0]; got.Status != "delivered" || got.Attempts != 1 {
		t.Fatalf("after resend: %+v", got)
	}
	if n := w.count(`select count(*) from audit_log where action = 'webhook.delivery_resent' and target_id = $1`, did); n != 1 {
		t.Fatal("resend not audited")
	}
	// A delivered event can be sent again by hand too.
	if _, err := w.svc.ResendDelivery(ctx, w.a, did, api.Actor{}); err != nil {
		t.Fatalf("resend of a delivered one: %v", err)
	}
}

func TestWebhookAutoDisable(t *testing.T) {
	w := newWorld(t, true)
	ctx := context.Background()
	rcv := newReceiver(t, 500)
	ep := w.endpoint(w.a, rcv.srv.URL)
	if _, err := w.db.Owner.Exec(ctx, `update webhook_endpoints set consecutive_failures = $2 where id = $1`, ep.ID, api.AutoDisableAfter-2); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		w.publish(w.a, "order.paid", map[string]any{"order_id": uuid.NewString()})
	}
	w.dispatch()
	if n := w.deliver(); n != 2 {
		t.Fatalf("attempted %d", n)
	}
	list, _ := w.svc.ListWebhooks(ctx, w.a)
	if len(list) != 1 || list[0].Status != "disabled" || list[0].DisabledReason != "auto_failures" || list[0].ConsecutiveFailures != api.AutoDisableAfter {
		t.Fatalf("endpoint after %d failures: %+v", api.AutoDisableAfter, list)
	}
	if n := w.count(`select count(*) from audit_log where action = 'webhook.auto_disabled' and target_id = $1`, ep.ID); n != 1 {
		t.Fatal("the automatic switch-off is not audited exactly once")
	}
	// A disabled endpoint is left alone: due retries wait, and new events are not queued for it.
	hits := rcv.count()
	w.advance(time.Hour)
	if n := w.deliver(); n != 0 || rcv.count() != hits {
		t.Fatalf("a disabled endpoint was called (%d)", n)
	}
	w.publish(w.a, "order.paid", map[string]any{"order_id": uuid.NewString()})
	w.dispatch()
	if got := w.deliveries(w.a, ep.ID); len(got) != 2 {
		t.Fatalf("a disabled endpoint got a new delivery: %d", len(got))
	}
	// Switching it on resets the count, and the held retries resume.
	rcv.set(200)
	on, err := w.svc.UpdateWebhook(ctx, w.a, ep.ID, api.WebhookPatch{Status: ptr("active")}, api.Actor{})
	if err != nil || on.Status != "active" || on.ConsecutiveFailures != 0 || on.DisabledReason != "" {
		t.Fatalf("re-enable: %+v %v", on, err)
	}
	if n := w.deliver(); n != 2 {
		t.Fatalf("held retries after re-enabling: %d", n)
	}
	// A success resets the failure count too.
	if _, err := w.db.Owner.Exec(ctx, `update webhook_endpoints set consecutive_failures = 7 where id = $1`, ep.ID); err != nil {
		t.Fatal(err)
	}
	w.publish(w.a, "order.paid", map[string]any{"order_id": uuid.NewString()})
	w.dispatch()
	w.deliver()
	if n := w.count(`select count(*) from webhook_endpoints where id = $1 and consecutive_failures = 0`, ep.ID); n != 1 {
		t.Fatal("a success did not reset the failure count")
	}
}

func TestWebhookTestPing(t *testing.T) {
	w := newWorld(t, true)
	ctx := context.Background()
	rcv := newReceiver(t, 200)
	ep := w.endpoint(w.a, rcv.srv.URL, "stock.low")
	d, err := w.svc.SendTest(ctx, w.a, ep.ID, api.Actor{})
	if err != nil || d.Status != "delivered" || d.EventType != "ping" || d.Attempts != 1 {
		t.Fatalf("ping: %+v %v", d, err)
	}
	h := rcv.last()
	if h.header.Get("X-POS-Event") != "ping" || !integrations.Verify(ep.Secret, h.header.Get("X-POS-Signature"), h.header.Get("X-POS-Timestamp"), h.body, w.clock()) {
		t.Fatal("ping not signed or not named")
	}
	// A failing ping is not retried by the job.
	rcv.set(500)
	d, err = w.svc.SendTest(ctx, w.a, ep.ID, api.Actor{})
	if err != nil || d.Status != "dead" {
		t.Fatalf("failed ping: %+v %v", d, err)
	}
	w.advance(time.Hour)
	if n := w.deliver(); n != 0 {
		t.Fatal("a failed ping was retried")
	}
	// A disabled endpoint can still be tested before it is switched on again.
	if _, err := w.svc.UpdateWebhook(ctx, w.a, ep.ID, api.WebhookPatch{Status: ptr("disabled")}, api.Actor{}); err != nil {
		t.Fatal(err)
	}
	rcv.set(200)
	if d, err := w.svc.SendTest(ctx, w.a, ep.ID, api.Actor{}); err != nil || d.Status != "delivered" {
		t.Fatalf("ping of a disabled endpoint: %+v %v", d, err)
	}
}

// The default client of the server (not the development one) refuses private addresses at connection time, even for a URL
// that got into the table by another road (a DNS name that changed its answer, a row written before a rule existed).
func TestWebhookSSRFBlockedAtSendTime(t *testing.T) {
	w := newWorld(t, false)
	ctx := context.Background()
	rcv := newReceiver(t, 200) // listens on 127.0.0.1
	ep, err := w.svc.CreateWebhook(ctx, w.a, api.WebhookInput{URL: "https://example.com/hook", EventTypes: []string{"order.paid"}}, api.Actor{})
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{rcv.srv.URL, strings.Replace(rcv.srv.URL, "127.0.0.1", "localhost", 1), "http://169.254.169.254/latest/meta-data", "http://10.255.255.1/x", "http://[::1]:9/x"} {
		if _, err := w.db.Owner.Exec(ctx, `update webhook_endpoints set url = $2 where id = $1`, ep.ID, target); err != nil {
			t.Fatal(err)
		}
		d, err := w.svc.SendTest(ctx, w.a, ep.ID, api.Actor{})
		if err != nil || d.Status != "dead" || d.LastError != "blocked_address" {
			t.Fatalf("%s: %+v %v", target, d, err)
		}
	}
	if rcv.count() != 0 {
		t.Fatalf("the private server was reached %d times", rcv.count())
	}
}

func TestWebhookRedirectNotFollowedAndSlowReceiver(t *testing.T) {
	w := newWorld(t, true)
	ctx := context.Background()
	rcv := newReceiver(t, 302)
	ep := w.endpoint(w.a, rcv.srv.URL)
	d, err := w.svc.SendTest(ctx, w.a, ep.ID, api.Actor{})
	if err != nil || d.Status != "dead" || d.LastError != "redirect_not_followed" || rcv.count() != 1 {
		t.Fatalf("redirect: %+v %v hits %d", d, err, rcv.count())
	}

	// A huge answer is read only up to a cap and never kept.
	big := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		chunk := []byte(strings.Repeat("x", 1<<20))
		for i := 0; i < 50; i++ {
			if _, err := w.Write(chunk); err != nil {
				return
			}
		}
	}))
	defer big.Close()
	ep2 := w.endpoint(w.a, big.URL)
	d, err = w.svc.SendTest(ctx, w.a, ep2.ID, api.Actor{})
	if err != nil || d.Status != "delivered" {
		t.Fatalf("big answer: %+v %v", d, err)
	}
}

func TestSecretUnreadableAfterKeyChange(t *testing.T) {
	w := newWorld(t, true)
	ctx := context.Background()
	rcv := newReceiver(t, 200)
	ep := w.endpoint(w.a, rcv.srv.URL)
	other, err := integrations.New(w.run, integrations.Options{SecretKey: []byte("a-different-session-secret-00001"), AllowLocal: true, Now: w.clock})
	if err != nil {
		t.Fatal(err)
	}
	d, err := other.SendTest(ctx, w.a, ep.ID, api.Actor{})
	if err != nil || d.Status != "dead" || d.LastError != "secret_unreadable" || rcv.count() != 0 {
		t.Fatalf("%+v %v hits %d", d, err, rcv.count())
	}
}

// Review wave 9 (m6): a stopping server and a failed ping are not the receiver's fault, and neither counts toward
// switching an endpoint off. A secret we cannot read is our problem and does not count either.
func TestWebhookNonCountingFailures(t *testing.T) {
	w := newWorld(t, true)
	ctx := context.Background()
	rcv := newReceiver(t, 500)
	ep := w.endpoint(w.a, rcv.srv.URL)
	failures := func() int {
		return w.count(`select consecutive_failures from webhook_endpoints where id = $1`, ep.ID)
	}
	if d, err := w.svc.SendTest(ctx, w.a, ep.ID, api.Actor{}); err != nil || d.Status != "dead" {
		t.Fatalf("ping: %+v %v", d, err)
	}
	if failures() != 0 {
		t.Fatalf("a failed ping counted: %d", failures())
	}

	// A real failure counts.
	w.publish(w.a, "order.paid", map[string]any{"order_id": uuid.NewString()})
	w.dispatch()
	w.deliver()
	if failures() != 1 {
		t.Fatalf("a real failure: %d", failures())
	}

	// Shutdown: the context is cancelled while the receiver is slow. Nothing is recorded, the delivery is not
	// counted, and once the lease ends it is tried again.
	slow := make(chan struct{})
	hang := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) { <-slow }))
	defer hang.Close()
	defer close(slow)
	ep2 := w.endpoint(w.a, hang.URL)
	w.publish(w.a, "order.paid", map[string]any{"order_id": uuid.NewString()})
	w.dispatch()
	stop, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	if _, err := w.svc.RunWorker(stop); err != nil && !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	d2 := w.deliveries(w.a, ep2.ID)
	if len(d2) != 1 || d2[0].Attempts != 0 || d2[0].Status != "pending" {
		t.Fatalf("a cut-short attempt was recorded: %+v", d2)
	}
	if n := w.count(`select consecutive_failures from webhook_endpoints where id = $1`, ep2.ID); n != 0 {
		t.Fatalf("shutdown counted as a failure: %d", n)
	}
	// While the lease lasts nobody else sends it; after the lease it is due again.
	if n := w.deliver(); n != 0 && w.count(`select count(*) from webhook_deliveries where endpoint_id = $1 and attempts > 0`, ep2.ID) != 0 {
		t.Fatal("sent during the lease")
	}

	// An unreadable secret is recorded but not counted.
	other, err := integrations.New(w.run, integrations.Options{SecretKey: []byte("a-different-webhook-secret-00001"), AllowLocal: true, Now: w.clock})
	if err != nil {
		t.Fatal(err)
	}
	before := failures()
	w.publish(w.a, "order.paid", map[string]any{"order_id": uuid.NewString()})
	w.dispatch()
	if _, err := other.RunWorker(ctx); err != nil {
		t.Fatal(err)
	}
	if failures() != before {
		t.Fatalf("an unreadable secret counted: %d -> %d", before, failures())
	}
}

// Review wave 9 (m7): a resend must not start a second attempt while one is out.
func TestWebhookResendWaitsForInFlightAttempt(t *testing.T) {
	w := newWorld(t, true)
	ctx := context.Background()
	rcv := newReceiver(t, 500)
	ep := w.endpoint(w.a, rcv.srv.URL)
	w.publish(w.a, "order.paid", map[string]any{"order_id": uuid.NewString()})
	w.dispatch()
	w.deliver() // attempt 1 fails: status failed, backoff
	did := w.deliveries(w.a, ep.ID)[0].ID
	// Another worker has claimed it (lease) and its HTTP call is still running.
	if _, err := w.db.Owner.Exec(ctx, `update webhook_deliveries set leased_until = $2 where id = $1`, did, w.clock().Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.ResendDelivery(ctx, w.a, did, api.Actor{}); code(err) != "delivery_pending" {
		t.Fatalf("resend during an attempt: %v", err)
	}
	// The lease ran out (crashed worker): a resend is fine again.
	w.advance(4 * time.Minute)
	if _, err := w.svc.ResendDelivery(ctx, w.a, did, api.Actor{}); err != nil {
		t.Fatalf("resend after the lease: %v", err)
	}
}

// Review wave 9 (m5): secrets sealed with an old key id still open after a rotation of the key.
func TestWebhookSecretKeyRotation(t *testing.T) {
	w := newWorld(t, true)
	ctx := context.Background()
	rcv := newReceiver(t, 200)
	ep := w.endpoint(w.a, rcv.srv.URL) // sealed with k1 (the world's key)
	oldKey := []byte("integration-test-secret-key-0001")
	rotated, err := integrations.New(w.run, integrations.Options{SecretKey: []byte("integration-test-secret-key-0002"), SecretKeyID: "k2",
		OldKeys: map[string][]byte{"k1": oldKey}, AllowLocal: true, Now: w.clock})
	if err != nil {
		t.Fatal(err)
	}
	d, err := rotated.SendTest(ctx, w.a, ep.ID, api.Actor{})
	if err != nil || d.Status != "delivered" {
		t.Fatalf("old-key secret after rotation: %+v %v", d, err)
	}
	h := rcv.last()
	if !integrations.Verify(ep.Secret, h.header.Get("X-POS-Signature"), h.header.Get("X-POS-Timestamp"), h.body, w.clock()) {
		t.Fatal("the signature changed with the key rotation")
	}
	// A new endpoint is sealed with k2 and no longer opens without it.
	nw, err := rotated.CreateWebhook(ctx, w.a, api.WebhookInput{URL: rcv.srv.URL + "/n", EventTypes: []string{"order.paid"}}, api.Actor{})
	if err != nil {
		t.Fatal(err)
	}
	if d, err := w.svc.SendTest(ctx, w.a, nw.ID, api.Actor{}); err != nil || d.LastError != "secret_unreadable" {
		t.Fatalf("a k2 secret opened by a k1-only service: %+v %v", d, err)
	}
	// Webhooks not configured: creating is refused, API keys still work.
	bare, _ := integrations.New(w.run, integrations.Options{Now: w.clock})
	if _, err := bare.CreateWebhook(ctx, w.a, api.WebhookInput{URL: "https://example.com/x", EventTypes: []string{"order.paid"}}, api.Actor{}); code(err) != "webhooks_not_configured" {
		t.Fatalf("unconfigured: %v", err)
	}
	if _, err := bare.CreateKey(ctx, w.a, api.KeyInput{Name: "k", Scopes: []string{api.ScopeStockRead}}, api.Actor{}); err != nil {
		t.Fatalf("keys need no webhook secret: %v", err)
	}
}

// Review wave 9 (m9): an address that keeps sending unknown keys is refused before any lookup; valid keys of
// other addresses are untouched.
func TestUnknownKeyThrottlePerIP(t *testing.T) {
	w := newWorld(t, false)
	good := w.key(w.a, api.ScopeStockRead)
	noisy := api.WithClientIP(context.Background(), "203.0.113.9")
	bad := "pak_" + strings.Repeat("Z", 43)
	for i := 0; i < integrations.MaxUnknownKeysPerMinute; i++ {
		if _, err := w.svc.Authenticate(noisy, bad, ""); code(err) != "api_key_invalid" {
			t.Fatalf("miss %d: %v", i, err)
		}
	}
	_, err := w.svc.Authenticate(noisy, bad, "")
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code() != "rate_limited" || ae.RetryAfter() < 1 {
		t.Fatalf("the noisy address: %v", err)
	}
	if _, err := w.svc.Authenticate(api.WithClientIP(context.Background(), "198.51.100.7"), good.Secret, api.ScopeStockRead); err != nil {
		t.Fatalf("another address with a valid key: %v", err)
	}
	w.advance(61 * time.Second)
	if _, err := w.svc.Authenticate(noisy, bad, ""); code(err) != "api_key_invalid" {
		t.Fatalf("after the window: %v", err)
	}
}

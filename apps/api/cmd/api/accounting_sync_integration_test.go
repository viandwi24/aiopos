//go:build integration

package main

// PAR-21 (docs/specs/modules/finance-accounting.md "Sambungan eksternal"): the connection to an external accounting
// provider behind the sandbox, and the journal of a return to a supplier. Real Postgres, as pos_app.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	platformapi "pos/api/internal/core/platform/api"
	"pos/api/internal/modules/accounting"
	"pos/api/internal/modules/accounting/accountingsync"
	acc "pos/api/internal/modules/accounting/api"
	accstore "pos/api/internal/modules/accounting/store"
	papi "pos/api/internal/modules/purchasing/api"
	"pos/api/internal/platform/tenant"
)

const syncTestKey = "TESTKEY-SECRET-5678"

var syncTestSecret = []byte("0123456789abcdef0123456789abcdef")

// acctSyncWorld is an accounting world whose service has the sandbox provider.
type acctSyncWorld struct {
	*accWorld
	actor acc.Actor
}

func newAcctSyncWorld(t *testing.T) *acctSyncWorld {
	t.Helper()
	w := &acctSyncWorld{accWorld: newAccWorld(t)}
	if _, err := w.svc.WithSync(accounting.SyncOptions{Provider: accountingsync.Mock{Secret: []byte("mock-secret-0123456789")}, Secret: syncTestSecret, KeyID: "k1"}); err != nil {
		t.Fatal(err)
	}
	w.actor = acc.Actor{MembershipID: uuid.NullUUID{UUID: w.owner, Valid: true}}
	if _, err := w.svc.Accounts(context.Background(), w.a.biz, false); err != nil { // seeds the chart
		t.Fatal(err)
	}
	return w
}

// manual books a balanced entry dated today and returns its id.
func (w *acctSyncWorld) manual(t *testing.T, amount int64) uuid.UUID {
	t.Helper()
	now := time.Now().In(w.loc)
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	e, err := w.svc.CreateManual(context.Background(), w.a.biz, w.actor, acc.ManualEntry{ID: uuid.New(), Date: day, Memo: "Uji dorong", Lines: []acc.ManualLine{
		{AccountID: w.accountID(t, accCash), Debit: amount}, {AccountID: w.accountID(t, accEquity), Credit: amount}}})
	if err != nil {
		t.Fatal(err)
	}
	return e.ID
}

func (w *acctSyncWorld) mapAll(t *testing.T) {
	t.Helper()
	ms, err := w.svc.SyncMappings(context.Background(), w.a.biz)
	if err != nil {
		t.Fatal(err)
	}
	puts := make([]acc.SyncMappingPut, 0, len(ms))
	for _, m := range ms {
		puts = append(puts, acc.SyncMappingPut{AccountID: m.AccountID, ExternalCode: "EXT-" + m.Code})
	}
	if _, err := w.svc.SyncSetMappings(context.Background(), w.a.biz, puts); err != nil {
		t.Fatal(err)
	}
}

func (w *acctSyncWorld) pushes(t *testing.T, status string) []acc.SyncPush {
	t.Helper()
	ps, err := w.svc.SyncPushes(context.Background(), w.a.biz, status, 200)
	if err != nil {
		t.Fatal(err)
	}
	return ps
}

func TestAccountingSyncPushesOnceAndRetries(t *testing.T) {
	w := newAcctSyncWorld(t)
	ctx := context.Background()
	biz := w.a.biz

	st, err := w.svc.SyncStatus(ctx, biz)
	if err != nil || !st.Available || !st.Mock || st.Connection != nil || st.Provider != "mock" {
		t.Fatalf("status before connecting %+v %v", st, err)
	}
	if _, err := w.svc.SyncRun(ctx, biz); errCode(err) != "accounting_sync_no_connection" {
		t.Fatalf("run without connection: %v", err)
	}

	// The key is sealed: the stored bytes hold no part of it, the answer carries only its last four characters.
	c, err := w.svc.SyncConnect(ctx, biz, w.actor, acc.SyncConnect{Label: "Jurnal uji", Key: syncTestKey})
	if err != nil || c.KeyHint != "5678" || c.LastTestOK == nil || !*c.LastTestOK || c.MockMode != "ok" {
		t.Fatalf("connect %+v %v", c, err)
	}
	var sealed []byte
	if err := w.d.Owner.QueryRow(ctx, `select sealed_key from accounting_sync_connections where business_id = $1`, biz).Scan(&sealed); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte("SECRET")) || bytes.Contains(sealed, []byte(syncTestKey)) {
		t.Fatal("the access key is stored in clear")
	}
	// A sealed key cannot be copied to another business (the id is bound as additional data).
	if _, err := w.svc.SyncConnect(ctx, w.b.biz, acc.Actor{}, acc.SyncConnect{Key: syncTestKey}); err != nil {
		t.Fatal(err)
	}
	w.exec(t, w.b.biz, `update accounting_sync_connections set sealed_key = $2 where business_id = $1`, w.b.biz, sealed)
	if _, err := w.svc.SyncTest(ctx, w.b.biz); errCode(err) != "accounting_sync_invalid" {
		t.Fatalf("a copied sealed key opened: %v", err)
	}

	// Two entries of today; nothing is mapped yet, so both fail and say which account is missing.
	e1 := w.manual(t, 1000)
	e2 := w.manual(t, 2500)
	res, err := w.svc.SyncRun(ctx, biz)
	if err != nil || res.Enqueued != 2 || res.Sent != 0 || res.Failed != 2 {
		t.Fatalf("first run %+v %v", res, err)
	}
	failed := w.pushes(t, "failed")
	if len(failed) != 2 || !strings.Contains(failed[0].LastError, "belum dipetakan") || failed[0].Attempts != 1 {
		t.Fatalf("failed pushes %+v", failed)
	}
	if st, _ = w.svc.SyncStatus(ctx, biz); st.Failed != 2 || st.Unmapped == 0 {
		t.Fatalf("status %+v", st)
	}
	// A failed push stays failed until someone retries: another run sends nothing.
	if res, err = w.svc.SyncRun(ctx, biz); err != nil || res.Enqueued != 0 || res.Sent != 0 || res.Failed != 0 {
		t.Fatalf("run with only failed pushes %+v %v", res, err)
	}

	// Map the accounts and retry everything: each entry reaches the provider once.
	w.mapAll(t)
	res, err = w.svc.SyncRetry(ctx, biz, nil)
	if err != nil || res.Sent != 2 || res.Failed != 0 {
		t.Fatalf("retry %+v %v", res, err)
	}
	sent := w.pushes(t, "sent")
	if len(sent) != 2 {
		t.Fatalf("sent %+v", sent)
	}
	refs := map[string]string{}
	for _, p := range sent {
		if p.ExternalRef == "" || p.Attempts != 1 || p.PushedAt == nil || p.LastError != "" {
			t.Fatalf("sent push %+v", p)
		}
		refs[p.EntryID.String()] = p.ExternalRef
	}
	var payload []byte
	if err := w.d.Owner.QueryRow(ctx, `select payload from accounting_sync_pushes where business_id = $1 and entry_id = $2`, biz, e1).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(payload), "EXT-1-1000") || strings.Contains(string(payload), "TESTKEY") {
		t.Fatalf("payload %s", payload)
	}

	// Nothing more to send: running again, and the worker, push nothing and change no reference.
	if res, err = w.svc.SyncRun(ctx, biz); err != nil || res.Enqueued != 0 || res.Sent != 0 {
		t.Fatalf("idempotent run %+v %v", res, err)
	}
	if n, err := w.svc.RunSyncWorker(ctx); err != nil || n != 0 {
		t.Fatalf("worker with nothing to do: %d %v", n, err)
	}
	for _, p := range w.pushes(t, "sent") {
		if refs[p.EntryID.String()] != p.ExternalRef || p.Attempts != 1 {
			t.Fatalf("a sent push changed: %+v", p)
		}
	}
	if n := w.count(t, biz, `select count(*) from accounting_sync_pushes where business_id = $1 and entry_id in ($2, $3)`, biz, e1, e2); n != 2 {
		t.Fatalf("%d push rows for 2 entries", n)
	}

	// The simulated failure: a new entry is refused. The first refusals schedule an automatic retry (pending, with the
	// error and a later next_attempt_at, not due yet so another run leaves it alone); once the attempts are used up it
	// is "failed" and waits for a person, who retries it after the simulation is switched back.
	if c, err = w.svc.SyncSimulate(ctx, biz, "fail"); err != nil || c.MockMode != "fail" {
		t.Fatalf("simulate fail %+v %v", c, err)
	}
	e3 := w.manual(t, 777)
	if res, err = w.svc.SyncRun(ctx, biz); err != nil || res.Enqueued != 1 || res.Failed != 1 || res.Sent != 0 {
		t.Fatalf("run during simulated failure %+v %v", res, err)
	}
	pend := w.pushes(t, "pending")
	if len(pend) != 1 || pend[0].EntryID != e3 || pend[0].Attempts != 1 || !strings.Contains(pend[0].LastError, "simulasi gagal") {
		t.Fatalf("retry scheduled after the first refusal %+v", pend)
	}
	if res, err = w.svc.SyncRun(ctx, biz); err != nil || res.Sent != 0 || res.Failed != 0 {
		t.Fatalf("a retry that is not due was tried: %+v %v", res, err)
	}
	for i := 2; i <= 5; i++ { // time passes: every retry is due, each is refused again
		w.exec(t, biz, `update accounting_sync_pushes set next_attempt_at = now() - interval '1 second' where business_id = $1 and status = 'pending'`, biz)
		if res, err = w.svc.SyncRun(ctx, biz); err != nil || res.Failed != 1 {
			t.Fatalf("attempt %d %+v %v", i, res, err)
		}
	}
	f := w.pushes(t, "failed")
	if len(f) != 1 || f[0].EntryID != e3 || f[0].Attempts != 5 || !strings.Contains(f[0].LastError, "simulasi gagal") {
		t.Fatalf("failed after the attempts ran out %+v", f)
	}
	if st, _ = w.svc.SyncStatus(ctx, biz); st.Failed != 1 || st.Pending != 0 || st.Sending != 0 {
		t.Fatalf("status with one failed push %+v", st)
	}
	if res, err = w.svc.SyncRun(ctx, biz); err != nil || res.Failed != 0 || res.Sent != 0 {
		t.Fatalf("a failed push was tried again by itself: %+v %v", res, err)
	}
	if res, err = w.svc.SyncRetry(ctx, biz, &f[0].ID); err != nil || res.Failed != 1 || res.Sent != 0 {
		t.Fatalf("manual retry while still failing %+v %v", res, err)
	}
	if got := w.pushes(t, "pending"); len(got) != 1 || got[0].Attempts != 1 {
		t.Fatalf("a manual retry starts the attempts over %+v", got)
	}
	if _, err = w.svc.SyncSimulate(ctx, biz, "ok"); err != nil {
		t.Fatal(err)
	}
	w.exec(t, biz, `update accounting_sync_pushes set status = 'failed' where business_id = $1 and status = 'pending'`, biz)
	if res, err = w.svc.SyncRetry(ctx, biz, &f[0].ID); err != nil || res.Sent != 1 || res.Failed != 0 {
		t.Fatalf("retry after the simulation is off %+v %v", res, err)
	}
	if _, err := w.svc.SyncRetry(ctx, biz, &f[0].ID); errCode(err) != "not_found" {
		t.Fatalf("retrying a push that was sent: %v", err)
	}
	if st, _ = w.svc.SyncStatus(ctx, biz); st.Sent != 3 || st.Failed != 0 || st.Pending != 0 {
		t.Fatalf("final status %+v", st)
	}

	// The background worker does the same for a new entry.
	w.manual(t, 10)
	if n, err := w.svc.RunSyncWorker(ctx); err != nil || n != 1 {
		t.Fatalf("worker %d %v", n, err)
	}

	// Disconnecting keeps the record of what was pushed.
	if err := w.svc.SyncDisconnect(ctx, biz); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.SyncTest(ctx, biz); errCode(err) != "accounting_sync_no_connection" {
		t.Fatalf("test after disconnect: %v", err)
	}
	if n := w.count(t, biz, `select count(*) from accounting_sync_pushes where business_id = $1 and status = 'sent'`, biz); n != 4 {
		t.Fatalf("%d sent pushes after disconnect", n)
	}
	// Business B never saw any of it.
	if ps, err := w.svc.SyncPushes(ctx, w.b.biz, "", 50); err != nil || len(ps) != 0 {
		t.Fatalf("business B pushes %+v %v", ps, err)
	}
}

// leaky is a provider that puts the key in its error message, like a careless real one might.
type leaky struct{ accountingsync.Mock }

func (leaky) TestConnection(_ context.Context, c accountingsync.Credentials) error {
	return fmt.Errorf("denied for key %s", c.Key)
}

func (leaky) PushEntries(_ context.Context, c accountingsync.Credentials, e []accountingsync.Entry) ([]accountingsync.Result, error) {
	return nil, fmt.Errorf("denied for key %s", c.Key)
}

func TestAccountingSyncSecretNeverLeaks(t *testing.T) {
	w := newAcctSyncWorld(t)
	ctx := context.Background()
	biz := w.a.biz
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(old) })

	if _, err := w.svc.WithSync(accounting.SyncOptions{Provider: leaky{Mock: accountingsync.Mock{Secret: []byte("mock-secret-0123456789")}}, Secret: syncTestSecret, KeyID: "k1"}); err != nil {
		t.Fatal(err)
	}
	c, err := w.svc.SyncConnect(ctx, biz, w.actor, acc.SyncConnect{Key: syncTestKey})
	if err != nil || c.LastTestOK == nil || *c.LastTestOK || strings.Contains(c.LastTestError, syncTestKey) || !strings.Contains(c.LastTestError, "***") {
		t.Fatalf("connect with a leaky provider %+v %v", c, err)
	}
	w.manual(t, 5)
	w.mapAll(t)
	if _, err := w.svc.SyncRun(ctx, biz); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.RunSyncWorker(ctx); err != nil {
		t.Fatal(err)
	}
	st, _ := w.svc.SyncStatus(ctx, biz)
	ps := w.pushes(t, "")
	body, _ := json.Marshal(map[string]any{"status": st, "pushes": ps, "connection": c})
	if bytes.Contains(body, []byte("SECRET")) || bytes.Contains(logs.Bytes(), []byte("SECRET")) {
		t.Fatalf("the key leaked.\nanswers: %s\nlogs: %s", body, logs.String())
	}
	var n int
	if err := w.d.Owner.QueryRow(ctx, `select count(*) from accounting_sync_pushes where business_id = $1 and (last_error like '%SECRET%' or payload::text like '%SECRET%')`, biz).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d push rows hold the key (%v)", n, err)
	}
}

func TestAccountingSyncAvailability(t *testing.T) {
	w := newAccWorld(t) // no provider: ACCOUNTING_SYNC_PROVIDER=none
	ctx := context.Background()
	if st, err := w.svc.SyncStatus(ctx, w.a.biz); err != nil || st.Available || st.Provider != "none" {
		t.Fatalf("status %+v %v", st, err)
	}
	if _, err := w.svc.SyncConnect(ctx, w.a.biz, acc.Actor{}, acc.SyncConnect{Key: syncTestKey}); errCode(err) != "accounting_sync_unavailable" {
		t.Fatalf("connect without provider: %v", err)
	}
	if _, err := w.svc.WithSync(accounting.SyncOptions{Provider: accountingsync.Mock{Secret: []byte("mock-secret-0123456789")}}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.SyncConnect(ctx, w.a.biz, acc.Actor{}, acc.SyncConnect{Key: syncTestKey}); errCode(err) != "accounting_sync_not_configured" {
		t.Fatalf("connect without the storage key: %v", err)
	}
	if _, err := w.svc.WithSync(accounting.SyncOptions{Provider: accountingsync.Mock{Secret: []byte("mock-secret-0123456789")}, Secret: syncTestSecret, KeyID: "k1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.SyncConnect(ctx, w.a.biz, acc.Actor{}, acc.SyncConnect{Key: "  "}); errCode(err) != "accounting_sync_invalid" {
		t.Fatalf("empty key: %v", err)
	}
	if _, err := w.svc.SyncSimulate(ctx, w.a.biz, "fail"); errCode(err) != "accounting_sync_no_connection" {
		t.Fatalf("simulate without connection: %v", err)
	}
	if _, err := w.found.Modules.Disable(ctx, w.a.biz, acc.Key, platformapi.Actor{}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.SyncStatus(ctx, w.a.biz); errCode(err) != "module_not_active" {
		t.Fatalf("status while the module is off: %v", err)
	}
	if n, err := w.svc.RunSyncWorker(ctx); err != nil || n != 0 {
		t.Fatalf("worker while off: %d %v", n, err)
	}
}

func TestAccountingSyncTablesAreGuarded(t *testing.T) {
	w := newAcctSyncWorld(t)
	ctx := context.Background()
	if _, err := w.svc.SyncConnect(ctx, w.a.biz, w.actor, acc.SyncConnect{Key: syncTestKey}); err != nil {
		t.Fatal(err)
	}
	w.manual(t, 1)
	if _, err := w.svc.SyncRun(ctx, w.a.biz); err != nil {
		t.Fatal(err)
	}
	pool := tenant.New(w.d.App)
	err := pool.Tx(ctx, w.a.biz, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `delete from accounting_sync_pushes where business_id = $1`, w.a.biz)
		return err
	})
	if err == nil || !strings.Contains(err.Error(), "P0001") && !strings.Contains(err.Error(), "forbid") {
		t.Fatalf("a push row was deleted or the refusal is not the guard: %v", err)
	}
	// Another business cannot write a push or a mapping for this one.
	err = pool.Tx(ctx, w.b.biz, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `insert into accounting_sync_account_map (business_id, account_id, external_code) values ($1, $2, 'X')`, w.a.biz, w.accountID(t, accCash))
		return err
	})
	if err == nil {
		t.Fatal("B wrote a mapping into A")
	}
}

// The journal of a return to a supplier (PAR-13 left it out): debt down, inventory down.
func TestAccountingJournalsPurchaseReturn(t *testing.T) {
	p := newPurchasingWorld(t)
	ctx := context.Background()
	biz := p.a.biz
	p.exec(t, biz, `insert into accounting_settings (business_id, start_at) values ($1, now() - interval '30 days')`, biz)
	acct := accounting.NewService(tenant.New(p.d.App), p.found.Modules, nil)
	if _, err := acct.Accounts(ctx, biz, false); err != nil {
		t.Fatal(err)
	}
	_, _ = p.received(t, "10", 5000)
	r := p.sendBack(t, "5", 5000, papi.SettleBill)

	net := func() map[string]int64 {
		rows, err := p.d.Owner.Query(ctx, `select a.code, sum(l.debit - l.credit)::bigint from accounting_entries e
			join accounting_lines l on l.business_id = e.business_id and l.entry_id = e.id
			join accounting_accounts a on a.business_id = l.business_id and a.id = l.account_id
			where e.business_id = $1 and e.source_type = 'purchase_return' and e.source_id = $2 group by a.code`, biz, r.ID)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		out := map[string]int64{}
		for rows.Next() {
			var c string
			var v int64
			if err := rows.Scan(&c, &v); err != nil {
				t.Fatal(err)
			}
			out[c] = v
		}
		return out
	}
	// Backfill catches the return up before any event is delivered; the event afterwards adds nothing.
	res, err := acct.Backfill(ctx, biz)
	if err != nil || res.Posted < 2 {
		t.Fatalf("backfill %+v %v", res, err)
	}
	if got := net(); len(got) != 2 || got[accPayable] != 25000 || got[accInv] != -25000 {
		t.Fatalf("return entry %v", got)
	}
	settle(t, p.found, p.d.Owner, p.a.biz, p.b.biz)
	var n int
	if err := p.d.Owner.QueryRow(ctx, `select count(*) from accounting_entries where business_id = $1 and source_type = 'purchase_return'`, biz).Scan(&n); err != nil || n != 1 {
		t.Fatalf("%d return entries (%v)", n, err)
	}
	if err := p.d.Owner.QueryRow(ctx, `select count(*) from (select entry_id from accounting_lines where business_id = $1 group by entry_id having sum(debit) <> sum(credit)) x`, biz).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d unbalanced entries", n)
	}
}

// A push is claimed as "sending" before the provider is called; a pass that died leaves it there, and the next pass
// recovers it once it is stale (no sooner), counting the lost attempt.
func TestAccountingSyncStaleSendingIsRecovered(t *testing.T) {
	w := newAcctSyncWorld(t)
	ctx := context.Background()
	biz := w.a.biz
	if _, err := w.svc.SyncConnect(ctx, biz, w.actor, acc.SyncConnect{Label: "Uji", Key: syncTestKey}); err != nil {
		t.Fatal(err)
	}
	w.mapAll(t)
	w.manual(t, 500)
	if res, err := w.svc.SyncRun(ctx, biz); err != nil || res.Sent != 1 {
		t.Fatalf("first run %+v %v", res, err)
	}
	// A crashed pass: claimed a minute ago and never marked.
	w.exec(t, biz, `update accounting_sync_pushes set status = 'sending', attempts = 0, external_ref = null, pushed_at = null,
		sending_at = now() - interval '1 minute' where business_id = $1`, biz)
	if st, _ := w.svc.SyncStatus(ctx, biz); st.Sending != 1 {
		t.Fatalf("status %+v", st)
	}
	if res, err := w.svc.SyncRun(ctx, biz); err != nil || res.Sent != 0 {
		t.Fatalf("a fresh claim was taken over: %+v %v", res, err)
	}
	if got := w.pushes(t, "sending"); len(got) != 1 {
		t.Fatalf("a fresh sending push disappeared: %+v", got)
	}
	// Stale: recovered and sent in the same pass, the lost attempt counted.
	w.exec(t, biz, `update accounting_sync_pushes set sending_at = now() - interval '10 minutes' where business_id = $1`, biz)
	res, err := w.svc.SyncRun(ctx, biz)
	if err != nil || res.Sent != 1 {
		t.Fatalf("stale recovery %+v %v", res, err)
	}
	if got := w.pushes(t, "sent"); len(got) != 1 || got[0].Attempts != 2 {
		t.Fatalf("recovered push %+v", got)
	}
	// Stale and out of attempts: failed, for a person.
	w.exec(t, biz, `update accounting_sync_pushes set status = 'sending', attempts = 4, external_ref = null, pushed_at = null,
		sending_at = now() - interval '10 minutes' where business_id = $1`, biz)
	if _, err := w.svc.SyncRun(ctx, biz); err != nil {
		t.Fatal(err)
	}
	if got := w.pushes(t, "failed"); len(got) != 1 || got[0].Attempts != 5 {
		t.Fatalf("stale push out of attempts %+v", got)
	}
}

// The late answer of a turn that lost its claim (stale recovery gave the push away) must not overwrite what the new owner
// wrote: every result update is guarded by status = 'sending' and says how many rows it changed.
func TestAccountingSyncResultsOnlyLandOnASendingPush(t *testing.T) {
	w := newAcctSyncWorld(t)
	ctx := context.Background()
	biz := w.a.biz
	if _, err := w.svc.SyncConnect(ctx, biz, w.actor, acc.SyncConnect{Label: "Uji", Key: syncTestKey}); err != nil {
		t.Fatal(err)
	}
	w.mapAll(t)
	w.manual(t, 500)
	if res, err := w.svc.SyncRun(ctx, biz); err != nil || res.Sent != 1 {
		t.Fatalf("run %+v %v", res, err)
	}
	id := w.pushes(t, "sent")[0].ID
	txt := func(v string) pgtype.Text { return pgtype.Text{String: v, Valid: true} }
	run := func(status string, f func(q *accstore.Queries, now time.Time) (int64, error)) int64 {
		t.Helper()
		w.exec(t, biz, `update accounting_sync_pushes set status = $2, attempts = 1, external_ref = case when $2 = 'sent' then 'OLD' end, pushed_at = case when $2 = 'sent' then now() end, last_error = null,
			sending_at = case when $2 = 'sending' then now() else null end where id = $1`, id, status)
		var n int64
		err := tenant.New(w.d.App).Tx(ctx, biz, func(ctx context.Context, tx pgx.Tx) (err error) {
			n, err = f(accstore.New(tx), time.Now())
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	sent := func(q *accstore.Queries, now time.Time) (int64, error) {
		return q.SyncMarkSent(ctx, accstore.SyncMarkSentParams{BusinessID: biz, ID: id, ExternalRef: txt("LATE"), Payload: []byte("{}"), At: &now})
	}
	failed := func(q *accstore.Queries, now time.Time) (int64, error) {
		return q.SyncMarkFailed(ctx, accstore.SyncMarkFailedParams{BusinessID: biz, ID: id, At: now, LastError: txt("x"), MaxAttempts: 5, NextAttemptAt: now})
	}
	final := func(q *accstore.Queries, now time.Time) (int64, error) {
		return q.SyncMarkFailedFinal(ctx, accstore.SyncMarkFailedFinalParams{BusinessID: biz, ID: id, At: now, LastError: txt("x")})
	}
	for name, f := range map[string]func(*accstore.Queries, time.Time) (int64, error){"sent": sent, "failed": failed, "final": final} {
		for _, st := range []string{"pending", "sent", "failed"} {
			if n := run(st, f); n != 0 {
				t.Fatalf("%s changed a %s push", name, st)
			}
			if got := w.count(t, biz, `select count(*) from accounting_sync_pushes where id = $1 and status = $2 and attempts = 1 and external_ref is distinct from 'LATE'`, id, st); got != 1 {
				t.Fatalf("%s overwrote a %s push", name, st)
			}
		}
		if n := run("sending", f); n != 1 {
			t.Fatalf("%s did not land on a sending push", name)
		}
	}
}

//go:build integration

package main

// Digital receipt links (CORE-22): a token made on the device arrives with receipt.link after the
// sale, and the public read finds it without knowing the business. Over real Postgres as pos_app.

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/receipts"
	receiptsapi "pos/api/internal/core/receipts/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/tenant"
)

func newReceiptToken() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func (w *salesWorld) pushLink(t *testing.T, sh tenantShop, actor uuid.UUID, mutation uuid.UUID, payload any) syncapi.Result {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	w.seq++
	m := syncapi.Mutation{ID: mutation, DeviceSeq: w.seq, Type: receiptsapi.MutationReceiptLink, CreatedAt: time.Now().Add(-time.Minute), ActorID: actor, Payload: raw}
	res, _, err := w.svc.Push(context.Background(), sh.dev(), []syncapi.Mutation{m})
	if err != nil || len(res) != 1 {
		t.Fatalf("push: %v %v", res, err)
	}
	return res[0]
}

func linkBody(order uuid.UUID, token string) map[string]any {
	return map[string]any{"order_id": order, "token": token}
}

func TestReceiptLinkAndPublicRead(t *testing.T) {
	w := newBareSalesWorld(t)
	ctx := context.Background()
	s := w.a.sale()
	s.lines[0]["modifiers"] = []map[string]any{{"group_id": uuid.New(), "group_name": "Es", "modifier_id": uuid.New(), "name": "Es sedikit", "price_delta": 0}}
	want(t, w.push(t, w.a, w.a.cashier, s), syncapi.Applied, "")
	w.exec(t, w.a.biz, `update outlets set address = 'Jl. Melati 1' where id = $1`, w.a.outlet)

	svc := receipts.New(tenant.New(w.d.App), 0, nil)
	token := newReceiptToken()

	// Before the link is synced the page cannot find it (the offline case of CORE-22).
	if _, err := svc.Public(ctx, token); !errors.Is(err, receiptsapi.ErrNotFound) {
		t.Fatalf("unsynced token: %v", err)
	}

	m := uuid.New()
	want(t, w.pushLink(t, w.a, w.a.cashier, m, linkBody(s.id(), token)), syncapi.Applied, "")
	// Resent mutation and the same token in a new mutation change nothing.
	want(t, w.pushLink(t, w.a, w.a.cashier, m, linkBody(s.id(), token)), syncapi.Duplicate, "")
	want(t, w.pushLink(t, w.a, w.a.cashier, uuid.New(), linkBody(s.id(), token)), syncapi.Applied, "")
	if n := w.count(t, w.a.biz, `select count(*) from receipt_links`); n != 1 {
		t.Fatalf("%d links, want 1", n)
	}
	var stored string
	if err := w.d.Owner.QueryRow(ctx, `select token_hash from receipt_links`).Scan(&stored); err != nil || stored == token || stored != receiptsapi.HashToken(token) {
		t.Fatalf("stored %q: only the hash may be kept (%v)", stored, err)
	}

	rc, err := svc.Public(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	if rc.BusinessName != "Kopi" || rc.OutletName != "Utama" || rc.Number != s.order["number"] || rc.Status != "paid" || rc.Total != 55500 || rc.TaxTotal != 5500 {
		t.Fatalf("receipt %+v", rc)
	}
	if rc.OutletAddress == nil || *rc.OutletAddress != "Jl. Melati 1" || rc.CashierName == nil || *rc.CashierName != "Sari" || rc.Change != 4500 {
		t.Fatalf("address %v cashier %v change %d", rc.OutletAddress, rc.CashierName, rc.Change)
	}
	kopi := rc.Lines[0]
	if len(rc.Lines) == 2 && kopi.Name != "Kopi" {
		kopi = rc.Lines[1]
	}
	if len(rc.Lines) != 2 || kopi.Qty != "2" || kopi.Amount != 30000 || len(kopi.Modifiers) != 1 || kopi.Modifiers[0] != "Es sedikit" {
		t.Fatalf("lines %+v", rc.Lines)
	}
	if len(rc.Payments) != 1 || rc.Payments[0].Amount != 55500 || rc.Payments[0].Method == "" {
		t.Fatalf("payments %+v", rc.Payments)
	}
	if !rc.ExpiresAt.Equal(rc.ClosedAt.AddDate(0, 12, 0)) {
		t.Fatalf("expires %s closed %s", rc.ExpiresAt, rc.ClosedAt)
	}

	// The receipt settings decide what shows (CORE-21 rule 3).
	w.exec(t, w.a.biz, `update business_settings set receipt_show_address = false, receipt_show_cashier = false, receipt_footer = 'Sampai jumpa' where business_id = $1`, w.a.biz)
	rc, err = svc.Public(ctx, token)
	if err != nil || rc.OutletAddress != nil || rc.CashierName != nil || rc.Footer != "Sampai jumpa" {
		t.Fatalf("settings off: %v %v %q %v", rc.OutletAddress, rc.CashierName, rc.Footer, err)
	}

	// One character changed is a different token: not found (T22.2). So is a malformed one.
	other := []byte(token)
	if other[0] == 'A' {
		other[0] = 'B'
	} else {
		other[0] = 'A'
	}
	for _, tok := range []string{string(other), "short", token + "x", s.id().String()} {
		if _, err := svc.Public(ctx, tok); !errors.Is(err, receiptsapi.ErrNotFound) {
			t.Errorf("token %q: %v", tok, err)
		}
	}
}

// TestReceiptLinkExpiry: 12 months after payment the link answers receipt_expired (T22.6), one day
// before it still opens. The clock is moved, not the data.
func TestReceiptLinkExpiry(t *testing.T) {
	w := newBareSalesWorld(t)
	ctx := context.Background()
	s := w.a.sale()
	want(t, w.push(t, w.a, w.a.cashier, s), syncapi.Applied, "")
	token := newReceiptToken()
	want(t, w.pushLink(t, w.a, w.a.cashier, uuid.New(), linkBody(s.id(), token)), syncapi.Applied, "")

	var closed time.Time
	if err := w.d.Owner.QueryRow(ctx, `select closed_at from orders where id = $1`, s.id()).Scan(&closed); err != nil {
		t.Fatal(err)
	}
	limit := closed.UTC().AddDate(0, 12, 0)
	before := receipts.New(tenant.New(w.d.App), 12, func() time.Time { return limit.Add(-24 * time.Hour) })
	after := receipts.New(tenant.New(w.d.App), 12, func() time.Time { return limit.Add(24 * time.Hour) })
	if _, err := before.Public(ctx, token); err != nil {
		t.Fatalf("a day before the limit: %v", err)
	}
	if _, err := after.Public(ctx, token); !errors.Is(err, receiptsapi.ErrExpired) {
		t.Fatalf("a day after the limit: %v", err)
	}
}

func TestReceiptLinkRefusals(t *testing.T) {
	w := newBareSalesWorld(t)
	s := w.a.sale()
	want(t, w.push(t, w.a, w.a.cashier, s), syncapi.Applied, "")
	token := newReceiptToken()

	want(t, w.pushLink(t, w.a, w.a.cashier, uuid.New(), map[string]any{"order_id": s.id(), "token": "not-a-token"}), syncapi.Rejected, receiptsapi.RejectInvalidPayload)
	want(t, w.pushLink(t, w.a, w.a.cashier, uuid.New(), linkBody(uuid.New(), token)), syncapi.Rejected, receiptsapi.RejectOrderNotFound)
	// Someone of the other business cannot act here.
	want(t, w.pushLink(t, w.a, w.a.other, uuid.New(), linkBody(s.id(), token)), syncapi.Rejected, receiptsapi.RejectUnknownActor)
	// The order of business A is not visible to a device of business B.
	want(t, w.pushLink(t, w.b, w.b.cashier, uuid.New(), linkBody(s.id(), token)), syncapi.Rejected, receiptsapi.RejectOrderNotFound)

	want(t, w.pushLink(t, w.a, w.a.cashier, uuid.New(), linkBody(s.id(), token)), syncapi.Applied, "")
	// The same token for another order, in this business or the other one, is refused.
	s2 := w.a.sale()
	want(t, w.push(t, w.a, w.a.cashier, s2), syncapi.Applied, "")
	want(t, w.pushLink(t, w.a, w.a.cashier, uuid.New(), linkBody(s2.id(), token)), syncapi.Rejected, receiptsapi.RejectTokenTaken)
	sb := w.b.sale()
	want(t, w.push(t, w.b, w.b.cashier, sb), syncapi.Applied, "")
	want(t, w.pushLink(t, w.b, w.b.cashier, uuid.New(), linkBody(sb.id(), token)), syncapi.Rejected, receiptsapi.RejectTokenTaken)
	if n := w.count(t, w.b.biz, `select count(*) from receipt_links where business_id = $1`, w.b.biz); n != 0 {
		t.Fatalf("business B sees %d links", n)
	}
}

// TestReceiptLinkIsolation: pos_app in business B sees no link of A, and the lookup policy without
// the right hash shows nothing; with it, it shows the row but cannot change it.
func TestReceiptLinkIsolation(t *testing.T) {
	w := newBareSalesWorld(t)
	ctx := context.Background()
	s := w.a.sale()
	want(t, w.push(t, w.a, w.a.cashier, s), syncapi.Applied, "")
	token := newReceiptToken()
	want(t, w.pushLink(t, w.a, w.a.cashier, uuid.New(), linkBody(s.id(), token)), syncapi.Applied, "")

	r := tenant.New(w.d.App)
	var n int
	if err := r.ReadTx(ctx, w.b.biz, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select count(*) from receipt_links`).Scan(&n)
	}); err != nil || n != 0 {
		t.Fatalf("business B sees %d links (%v)", n, err)
	}
	if err := r.LookupTx(ctx, tenant.Lookup{ReceiptTokenHash: receiptsapi.HashToken(newReceiptToken())}, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select count(*) from receipt_links`).Scan(&n)
	}); err != nil || n != 0 {
		t.Fatalf("lookup with another hash sees %d links (%v)", n, err)
	}
	if err := r.LookupTx(ctx, tenant.Lookup{ReceiptTokenHash: receiptsapi.HashToken(token)}, func(ctx context.Context, tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `select count(*) from receipt_links`).Scan(&n); err != nil {
			return err
		}
		// Only the link itself: the order stays behind its tenant policy.
		var orders int
		if err := tx.QueryRow(ctx, `select count(*) from orders`).Scan(&orders); err != nil {
			return err
		}
		if orders != 0 {
			t.Errorf("lookup sees %d orders", orders)
		}
		return nil
	}); err != nil || n != 1 {
		t.Fatalf("lookup with the hash sees %d links (%v)", n, err)
	}
	// The lookup is read only: it reaches no row to change.
	if err := r.LookupTx(ctx, tenant.Lookup{ReceiptTokenHash: receiptsapi.HashToken(token)}, func(ctx context.Context, tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `update receipt_links set order_id = order_id`)
		if err == nil && tag.RowsAffected() != 0 {
			t.Errorf("lookup updated %d links", tag.RowsAffected())
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// Inside its own business a link is append-only.
	if err := r.Tx(ctx, w.a.biz, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `delete from receipt_links`)
		return err
	}); err == nil {
		t.Fatal("a link was deleted")
	}
	if n != 1 {
		t.Fatalf("lookup with the hash sees %d links", n)
	}
}

// TestReceiptLinkRefusesVoidedBill: only an open, unpaid bill is ever voided, so it has no receipt.
// receipt.link refuses it (order_not_paid), and a link row put there by hand is not served either.
func TestReceiptLinkRefusesVoidedBill(t *testing.T) {
	w, _ := newOpenBillWorld(t)
	ctx := context.Background()
	t0 := time.Now().UTC().Add(-10 * time.Minute)
	id, p := openBill(w.a, "takeaway", t0)
	want(t, w.mut(t, w.a.dev(), "order.save_open", p, t0), syncapi.Applied, "")
	w.exec(t, w.a.biz, `update memberships set role = 'supervisor' where id = $1`, w.a.cashier)
	want(t, w.mut(t, w.a.dev(), "order.void", map[string]any{"order_id": id, "reason_code": "customer_cancelled"}, t0.Add(time.Minute)), syncapi.Applied, "")
	if n := w.count(t, w.a.biz, `select count(*) from orders where id = $1 and status = 'voided'`, id); n != 1 {
		t.Fatal("the bill is not voided")
	}

	token := newReceiptToken()
	want(t, w.pushLink(t, w.a, w.a.cashier, uuid.New(), linkBody(id, token)), syncapi.Rejected, receiptsapi.RejectOrderNotPaid)

	w.exec(t, w.a.biz, `insert into receipt_links (business_id, token_hash, order_id, device_id, created_by, created_at)
		values ($1, $2, $3, $4, $5, now())`, w.a.biz, receiptsapi.HashToken(token), id, w.a.dev().ID, w.a.cashier)
	if _, err := receipts.New(tenant.New(w.d.App), 0, nil).Public(ctx, token); !errors.Is(err, receiptsapi.ErrNotFound) {
		t.Fatalf("voided bill served: %v", err)
	}
}

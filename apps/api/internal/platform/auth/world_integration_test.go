//go:build integration

package auth_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/dbtest"
	"pos/api/internal/platform/tenant"
)

// ---- memberships, lookup policies, devices ----

type world struct {
	*env
	biz1, biz2          uuid.UUID
	alice, bob, carol   uuid.UUID // alice: owner of biz1; bob: cashier of biz1 and manager of biz2; carol: nobody
	aliceM, bobM1       uuid.UUID
	deviceTok1, devTok2 string
}

func newWorld(t *testing.T) *world {
	t.Helper()
	ctx := context.Background()
	e := newEnv(t)
	w := &world{env: e, biz1: uuid.New(), biz2: uuid.New()}
	cat, err := dbtest.LoadCatalog(ctx, e.db.Owner)
	if err != nil {
		t.Fatal(err)
	}
	gen := dbtest.NewGenerator(cat, nil)
	for _, b := range []uuid.UUID{w.biz1, w.biz2} {
		if err := gen.Seed(ctx, e.db.Owner, b); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	w.alice, _ = e.signUp(t, "081111111111", "rahasia-alice")
	w.bob, _ = e.signUp(t, "082222222222", "rahasia-bobby")
	w.carol, _ = e.signUp(t, "083333333333", "rahasia-carol")

	w.aliceM, w.bobM1 = uuid.New(), uuid.New()
	for _, m := range []struct {
		id, biz, user uuid.UUID
		role          string
		remove        []string
	}{
		{w.aliceM, w.biz1, w.alice, "owner", nil},
		{w.bobM1, w.biz1, w.bob, "cashier", []string{"order.create"}},
		{uuid.New(), w.biz2, w.bob, "manager", nil},
	} {
		if _, err := e.db.Owner.Exec(ctx, `insert into memberships (id, business_id, user_id, display_name, role, permissions_remove)
			values ($1, $2, $3, 'x', $4, $5)`, m.id, m.biz, m.user, m.role, orEmpty(m.remove)); err != nil {
			t.Fatalf("membership: %v", err)
		}
	}
	w.deviceTok1 = w.pair(t, w.biz1)
	w.devTok2 = w.pair(t, w.biz2)
	return w
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// pair gives the seeded device of a business a known token.
func (w *world) pair(t *testing.T, biz uuid.UUID) string {
	t.Helper()
	tok, hash := auth.NewDeviceToken()
	tag, err := w.db.Owner.Exec(context.Background(), `update devices set token_hash = $2 where business_id = $1`, biz, hash)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("pair: %v rows=%d", err, tag.RowsAffected())
	}
	return tok
}

func TestMembershipsComeFromTheAccountOnly(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()

	ms, err := w.svc.Memberships(ctx, w.bob)
	if err != nil || len(ms) != 2 {
		t.Fatalf("bob memberships: %v %v", ms, err)
	}
	roles := map[uuid.UUID]auth.Role{}
	for _, m := range ms {
		roles[m.BusinessID] = m.Role
	}
	if roles[w.biz1] != auth.RoleCashier || roles[w.biz2] != auth.RoleManager {
		t.Fatalf("roles: %v", roles)
	}
	if ms, err := w.svc.Memberships(ctx, w.carol); err != nil || len(ms) != 0 {
		t.Fatalf("carol belongs nowhere: %v %v", ms, err)
	}
	if ms, _ := w.svc.Memberships(ctx, w.alice); len(ms) != 1 || ms[0].BusinessID != w.biz1 || ms[0].Role != auth.RoleOwner || !ms[0].Perms.Has(auth.DataExport) {
		t.Fatalf("alice: %+v", ms)
	}
}

func TestMemberChecksMembershipAndPermissions(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()

	m, err := w.svc.Member(ctx, w.bob, w.biz1)
	if err != nil || m.ID != w.bobM1 {
		t.Fatalf("bob in biz1: %+v %v", m, err)
	}
	if m.Perms.Has(auth.OrderCreate) || !m.Perms.Has(auth.CashPayIn) || m.Perms.Has(auth.OrderRefund) {
		t.Fatalf("permissions_remove / role defaults wrong: %v", m.Perms.Sorted())
	}
	// Alice is not in biz2, Carol is in nothing; the header cannot make them members.
	_, err = w.svc.Member(ctx, w.alice, w.biz2)
	wantCode(t, err, "not_a_member")
	_, err = w.svc.Member(ctx, w.carol, w.biz1)
	wantCode(t, err, "not_a_member")
	_, err = w.svc.Member(ctx, w.alice, uuid.New())
	wantCode(t, err, "not_a_member")

	// A disabled membership and a deleted business stop working.
	if _, err := w.db.Owner.Exec(ctx, `update memberships set status = 'disabled' where id = $1`, w.bobM1); err != nil {
		t.Fatal(err)
	}
	_, err = w.svc.Member(ctx, w.bob, w.biz1)
	wantCode(t, err, "not_a_member")
	if _, err := w.db.Owner.Exec(ctx, `update businesses set deleted_at = now() where id = $1`, w.biz2); err != nil {
		t.Fatal(err)
	}
	_, err = w.svc.Member(ctx, w.bob, w.biz2)
	wantCode(t, err, "not_a_member")
}

func TestLookupPoliciesExposeOnlyTheCallersRowsAndOnlyForReading(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	count := func(tx pgx.Tx, table string) int {
		var n int
		if err := tx.QueryRow(ctx, "select count(*) from "+table).Scan(&n); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		return n
	}

	// No lookup, no business: tenant tables are empty even though both businesses have rows.
	if err := w.run.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		for _, tb := range []string{"memberships", "businesses", "devices", "outlets"} {
			if n := count(tx, tb); n != 0 {
				t.Errorf("GlobalTx sees %d rows of %s", n, tb)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// The user lookup shows that user's memberships and businesses, and nothing else.
	if err := w.run.LookupTx(ctx, tenant.Lookup{UserID: w.alice}, func(ctx context.Context, tx pgx.Tx) error {
		if n := count(tx, "memberships"); n != 1 {
			t.Errorf("alice sees %d memberships, want 1", n)
		}
		if n := count(tx, "businesses"); n != 1 {
			t.Errorf("alice sees %d businesses, want 1", n)
		}
		for _, tb := range []string{"devices", "outlets", "products"} {
			if n := count(tx, tb); n != 0 {
				t.Errorf("a user lookup must not open %s (%d rows)", tb, n)
			}
		}
		// Read only: the policy grants SELECT, so writes find no row to change.
		for _, q := range []string{
			`update memberships set role = 'owner'`,
			`update businesses set name = 'hacked'`,
			`delete from memberships`,
		} {
			tag, err := tx.Exec(ctx, q)
			if err == nil && tag.RowsAffected() != 0 {
				t.Errorf("%q changed %d rows through a lookup", q, tag.RowsAffected())
			}
		}
		if _, err := tx.Exec(ctx, "savepoint s"); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `insert into memberships (id, business_id, user_id, display_name, role) values (gen_random_uuid(), $1, $2, 'x', 'owner')`, w.biz2, w.alice); err == nil {
			t.Error("a user lookup must not allow inserting a membership")
		}
		if _, err := tx.Exec(ctx, "rollback to savepoint s"); err != nil {
			return err
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Bob sees two businesses, never Alice's membership row.
	if err := w.run.LookupTx(ctx, tenant.Lookup{UserID: w.bob}, func(ctx context.Context, tx pgx.Tx) error {
		if n := count(tx, "memberships"); n != 2 {
			t.Errorf("bob sees %d memberships, want 2", n)
		}
		if n := count(tx, "businesses"); n != 2 {
			t.Errorf("bob sees %d businesses, want 2", n)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// The device lookup opens exactly one device row and nothing about people.
	hash := auth.HashDeviceToken(w.deviceTok1)
	if err := w.run.LookupTx(ctx, tenant.Lookup{DeviceTokenHash: hash}, func(ctx context.Context, tx pgx.Tx) error {
		if n := count(tx, "devices"); n != 1 {
			t.Errorf("device lookup sees %d devices, want 1", n)
		}
		for _, tb := range []string{"memberships", "businesses", "outlets", "products"} {
			if n := count(tx, tb); n != 0 {
				t.Errorf("device lookup must not open %s (%d rows)", tb, n)
			}
		}
		tag, err := tx.Exec(ctx, `update devices set revoked_at = null, name = 'x'`)
		if err == nil && tag.RowsAffected() != 0 {
			t.Error("device lookup must be read only")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// An unknown hash matches nothing, and an empty one must not match everything.
	for _, h := range []string{"nope", ""} {
		if err := w.run.LookupTx(ctx, tenant.Lookup{DeviceTokenHash: h}, func(ctx context.Context, tx pgx.Tx) error {
			if n := count(tx, "devices"); n != 0 {
				t.Errorf("hash %q matched %d devices", h, n)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDeviceTokens(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()

	d, err := w.svc.AuthenticateDevice(ctx, w.deviceTok1, false)
	if err != nil || d.BusinessID != w.biz1 {
		t.Fatalf("device 1: %+v %v", d, err)
	}
	d2, err := w.svc.AuthenticateDevice(ctx, w.devTok2, false)
	if err != nil || d2.BusinessID != w.biz2 || d2.ID == d.ID {
		t.Fatalf("device 2: %+v %v", d2, err)
	}
	for _, bad := range []string{"", "pdv_", "pdv_" + strings.Repeat("x", 43), w.deviceTok1 + "x", strings.TrimPrefix(w.deviceTok1, "pdv_"), strings.Repeat("p", 300)} {
		_, err := w.svc.AuthenticateDevice(ctx, bad, false)
		wantCode(t, err, "device_token_invalid")
	}
	// A session token is not a device token.
	_, s := w.env.signUp(t, "084444444444", "rahasia-dave")
	_, err = w.svc.AuthenticateDevice(ctx, s.Token, false)
	wantCode(t, err, "device_token_invalid")

	// Heartbeat written, throttled.
	var seen time.Time
	if err := w.db.Owner.QueryRow(ctx, `select last_seen_at from devices where id = $1`, d.ID).Scan(&seen); err != nil || seen.IsZero() {
		t.Fatalf("last_seen_at not set: %v", err)
	}

	// Revoked: refused at once.
	if _, err := w.db.Owner.Exec(ctx, `update devices set revoked_at = now() where id = $1`, d.ID); err != nil {
		t.Fatal(err)
	}
	_, err = w.svc.AuthenticateDevice(ctx, w.deviceTok1, false)
	wantCode(t, err, "device_revoked")
	// Only where the caller says so (push) is it let through, marked, and it is not counted as seen.
	if _, err := w.db.Owner.Exec(ctx, `update devices set last_seen_at = null where id = $1`, d.ID); err != nil {
		t.Fatal(err)
	}
	rd, err := w.svc.AuthenticateDevice(ctx, w.deviceTok1, true)
	if err != nil || !rd.Revoked || rd.ID != d.ID {
		t.Fatalf("revoked, allowed: %+v %v", rd, err)
	}
	var seenAfter *time.Time
	if err := w.db.Owner.QueryRow(ctx, `select last_seen_at from devices where id = $1`, d.ID).Scan(&seenAfter); err != nil || seenAfter != nil {
		t.Fatalf("a revoked device must not look alive: %v %v", seenAfter, err)
	}
	// A wrong token stays invalid even where revoked devices are allowed.
	_, err = w.svc.AuthenticateDevice(ctx, w.deviceTok1+"x", true)
	wantCode(t, err, "device_token_invalid")
	if _, err := w.svc.AuthenticateDevice(ctx, w.devTok2, false); err != nil {
		t.Fatalf("revoking one device must not touch another: %v", err)
	}
}

func TestDeviceTokenIsStoredHashed(t *testing.T) {
	w := newWorld(t)
	var n int
	if err := w.db.Owner.QueryRow(context.Background(), `select count(*) from devices where token_hash = $1`, w.deviceTok1).Scan(&n); err != nil || n != 0 {
		t.Fatal("device token must only exist as a hash")
	}
}

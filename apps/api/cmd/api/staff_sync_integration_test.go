//go:build integration

package main

// Staff reach a tablet through sync with the PIN hash, so a PIN is checked without internet
// (CORE-05 rules 4 and 6). Real Postgres, the readers main.go registers.

import (
	"context"
	"sort"
	"testing"

	"github.com/google/uuid"

	"pos/api/internal/core/staff"
	staffapi "pos/api/internal/core/staff/api"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/tenant"
)

func TestStaffReachTheDeviceWithTheirPINHash(t *testing.T) {
	w := newSyncWorld(t)
	svc := staff.New(tenant.New(w.d.App)).WithArgon(auth.TestArgon)
	// The generator fills every column; only the staff this test creates should exist for sync.
	if _, err := w.d.Owner.Exec(context.Background(), `update memberships set pin_hash = null`); err != nil {
		t.Fatal(err)
	}
	asOwner := func(ctx context.Context) context.Context {
		return auth.WithPrincipal(ctx, auth.Principal{
			Kind: auth.KindUser, UserID: uuid.New(), MembershipID: uuid.New(), Role: auth.RoleOwner,
			Perms: auth.Effective(auth.RoleOwner, nil, nil), Scope: auth.ScopeAll(),
		})
	}
	ctx, otherCtx := asOwner(w.ctx), asOwner(w.otherCtx)

	// A second outlet, and a supervisor who only works there.
	var elsewhere uuid.UUID = uuid.New()
	if _, err := w.d.Owner.Exec(context.Background(), `insert into outlets (id, business_id, code, name) values ($1, $2, 'ZZZ', 'Cabang')`, elsewhere, w.dev.BusinessID); err != nil {
		t.Fatal(err)
	}
	cashier, err := svc.Create(ctx, staffapi.CreateStaff{
		ID: uuid.New(), DisplayName: "Sari", Role: auth.RoleCashier, PIN: "4821", AllOutlets: true,
		PermissionsAdd: []string{"cash.pay_out"},
	})
	if err != nil {
		t.Fatal(err)
	}
	away, err := svc.Create(ctx, staffapi.CreateStaff{
		ID: uuid.New(), DisplayName: "Rina", Role: auth.RoleSupervisor, PIN: "482100", OutletIDs: []uuid.UUID{elsewhere},
	})
	if err != nil {
		t.Fatal(err)
	}
	stranger, err := svc.Create(otherCtx, staffapi.CreateStaff{
		ID: uuid.New(), DisplayName: "Orang Lain", Role: auth.RoleCashier, PIN: "4821", AllOutlets: true,
	})
	if err != nil { // the same PIN in another business is fine
		t.Fatal(err)
	}

	snap, _ := w.download(t, w.dev)
	if find(snap, "staff", away.ID) != nil {
		t.Fatal("staff of another outlet reached this tablet")
	}
	if find(snap, "staff", stranger.ID) != nil {
		t.Fatal("staff of another business reached this tablet")
	}
	c := find(snap, "staff", cashier.ID)
	if c == nil || c.Op != "upsert" || len(c.Data) == 0 {
		t.Fatalf("cashier missing from the snapshot: %+v", c)
	}
	var got staffapi.DeviceStaff
	strict(t, c.Data, &got)
	if got.DisplayName != "Sari" || got.Role != auth.RoleCashier || got.PINLength != 4 || got.DiscountLimitBP != 0 {
		t.Fatalf("staff = %+v", got)
	}
	if ok, _, err := auth.VerifyPassword(got.PINHash, "4821"); err != nil || !ok {
		t.Fatalf("the hash does not verify the PIN: %v %v", ok, err)
	}
	if ok, _, _ := auth.VerifyPassword(got.PINHash, "4822"); ok {
		t.Fatal("the hash accepts a wrong PIN")
	}
	want := auth.Effective(auth.RoleCashier, []string{"cash.pay_out"}, nil).Sorted()
	if len(got.Permissions) != len(want) || !sort.StringsAreSorted(got.Permissions) {
		t.Fatalf("permissions = %v, want %v", got.Permissions, want)
	}
	has := map[string]bool{}
	for _, p := range got.Permissions {
		has[p] = true
	}
	if !has["cash.pay_out"] || !has["order.create"] || has["order.refund"] {
		t.Fatalf("permissions = %v", got.Permissions)
	}

	// A pull after a PIN reset carries the new hash; after disabling it says to drop the person.
	page, err := w.svc.Pull(context.Background(), w.dev, 0, 500)
	if err != nil {
		t.Fatal(err)
	}
	cur := page.Cursor
	newPIN := "4833"
	if _, err := svc.Update(ctx, cashier.ID, staffapi.UpdateStaff{PIN: &newPIN}); err != nil {
		t.Fatal(err)
	}
	page, err = w.svc.Pull(context.Background(), w.dev, cur, 500)
	if err != nil || len(page.Changes) != 1 || page.Changes[0].Op != "upsert" {
		t.Fatalf("pull after reset: %+v %v", page, err)
	}
	strict(t, page.Changes[0].Data, &got)
	if ok, _, _ := auth.VerifyPassword(got.PINHash, newPIN); !ok {
		t.Fatal("the pulled hash is not the new PIN")
	}
	if ok, _, _ := auth.VerifyPassword(got.PINHash, "4821"); ok {
		t.Fatal("the old PIN still works on the tablet")
	}
	cur = page.Cursor

	off := "disabled"
	if _, err := svc.Update(ctx, cashier.ID, staffapi.UpdateStaff{Status: &off}); err != nil {
		t.Fatal(err)
	}
	page, err = w.svc.Pull(context.Background(), w.dev, cur, 500)
	if err != nil || len(page.Changes) != 1 {
		t.Fatalf("pull after disabling: %+v %v", page, err)
	}
	if ch := page.Changes[0]; ch.EntityID != cashier.ID || ch.Op != "archive" || len(ch.Data) != 0 {
		t.Fatalf("disable change = %+v", ch)
	}
	snap, _ = w.download(t, w.dev)
	if find(snap, "staff", cashier.ID) != nil {
		t.Fatal("a disabled person is in the snapshot")
	}

	// Moving the supervisor to this outlet makes them appear on its tablet.
	all := true
	cur = page.Cursor
	if _, err := svc.Update(ctx, away.ID, staffapi.UpdateStaff{AllOutlets: &all}); err != nil {
		t.Fatal(err)
	}
	page, err = w.svc.Pull(context.Background(), w.dev, cur, 500)
	if err != nil || len(page.Changes) != 1 || page.Changes[0].Op != "upsert" || page.Changes[0].EntityID != away.ID {
		t.Fatalf("pull after widening outlets: %+v %v", page, err)
	}
	strict(t, page.Changes[0].Data, &got)
	if got.Role != auth.RoleSupervisor || got.DiscountLimitBP != 2000 || got.PINLength != 6 {
		t.Fatalf("supervisor = %+v", got)
	}
}

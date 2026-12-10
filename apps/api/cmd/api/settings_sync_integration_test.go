//go:build integration

package main

// What a tablet needs besides catalog and staff: the pricing rules and receipt header of its
// business (entity "settings") and which modules are on (entity "business_module"). Real
// Postgres, the readers main.go registers.

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/core/platform"
)

func TestSettingsReachTheDeviceByBootstrapAndPull(t *testing.T) {
	w := newSyncWorld(t)
	ctx := context.Background()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := w.d.Owner.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	biz, other := w.dev.BusinessID, w.otherDev.BusinessID
	setTax := func(bp int) {
		exec(`update business_settings set tax_rate_bp = $2, tax_inclusive = false, service_charge_bp = 500,
			service_order_types = '{dine_in,takeaway}', rounding_mode = 'down', rounding_unit = 100,
			order_types_enabled = true, require_shift = true, blind_close = true, auto_lock_minutes = 10,
			receipt_footer = 'Terima kasih', receipt_auto_print = true where business_id = $1`, biz, bp)
	}
	setTax(1100)
	exec(`update businesses set name = 'Kopi Senja' where id = $1`, biz)
	exec(`update outlets set name = 'Senja Pusat', code = 'SNJ', address = 'Jl. Melati 1', phone = null where id = $1`, w.dev.OutletID)
	exec(`update business_settings set tax_rate_bp = 900 where business_id = $1`, other) // must never reach dev

	snap, cursor := w.download(t, w.dev)
	c := find(snap, platform.SettingsEntity, biz)
	if c == nil || c.Op != "upsert" || len(c.Data) == 0 {
		t.Fatalf("settings missing from the snapshot: %+v", c)
	}
	if find(snap, platform.SettingsEntity, other) != nil {
		t.Fatal("settings of another business reached this tablet")
	}
	var got platform.DeviceSettings
	strict(t, c.Data, &got)
	if got.ID != biz || got.TaxRateBP != 1100 || got.TaxInclusive || got.ServiceChargeBP != 500 ||
		len(got.ServiceOrderTypes) != 2 || got.RoundingMode != "down" || got.RoundingUnit != 100 ||
		!got.ShiftRequired || !got.BlindClose || got.AutoLockMinutes != 10 || !got.OrderTypesEnabled {
		t.Fatalf("settings = %+v", got)
	}
	r := got.Receipt
	if r.BusinessName != "Kopi Senja" || r.OutletName != "Senja Pusat" || r.OutletCode != "SNJ" ||
		r.Address == nil || *r.Address != "Jl. Melati 1" || r.Phone != nil || r.Footer != "Terima kasih" || !r.AutoPrint {
		t.Fatalf("receipt = %+v", r)
	}
	if got.Timezone == "" || got.Currency == "" {
		t.Fatalf("timezone/currency empty: %+v", got)
	}
	if got.Preset != "other" { // the column default, until the owner picks one (CORE-02)
		t.Fatalf("preset = %q, want the default other", got.Preset)
	}

	// A change the owner makes is pulled without a new bootstrap, in the state it has by then.
	setTax(0)
	exec(`insert into change_log (business_id, outlet_id, entity, entity_id, op) values ($1, null, $2, $1, 'upsert')`, biz, platform.SettingsEntity)
	page, err := w.svc.Pull(ctx, w.dev, cursor, 500)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Changes) != 1 || page.Changes[0].Entity != platform.SettingsEntity || page.Changes[0].Op != "upsert" {
		t.Fatalf("pull = %+v", page.Changes)
	}
	strict(t, page.Changes[0].Data, &got)
	if got.TaxRateBP != 0 {
		t.Fatalf("pulled tax = %d, want the new 0", got.TaxRateBP)
	}
	if got.Preset != "other" {
		t.Fatalf("pulled preset = %q", got.Preset)
	}
	// The other business's tablet is not told about it.
	page, err = w.svc.Pull(ctx, w.otherDev, 0, 500)
	if err != nil {
		t.Fatal(err)
	}
	for _, ch := range page.Changes {
		if ch.Entity == platform.SettingsEntity && ch.EntityID == biz {
			t.Fatal("a settings change leaked to another business")
		}
	}
}

func TestModulesThatAreOnReachTheDevice(t *testing.T) {
	w := newSyncWorld(t)
	ctx := context.Background()
	biz, other := w.dev.BusinessID, w.otherDev.BusinessID
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := w.d.Owner.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`delete from business_modules`)
	exec(`insert into business_modules (business_id, module_key, status) values ($1, 'cash', 'active'), ($1, 'old', 'disabled'), ($2, 'secret', 'active')`, biz, other)
	exec(`insert into business_modules (business_id, module_key, status, trial_ends_at) values ($1, 'ended', 'trial', now() - interval '1 day'), ($1, 'trial', 'trial', now() + interval '1 day')`, biz)

	snap, cursor := w.download(t, w.dev)
	on := func(key string) *platform.DeviceModule {
		if c := find(snap, platform.ChangeEntity, platform.ChangeEntityID(biz, key)); c != nil {
			var m platform.DeviceModule
			strict(t, c.Data, &m)
			if m.Key != key || m.ID != c.EntityID {
				t.Fatalf("module = %+v", m)
			}
			return &m
		}
		return nil
	}
	if on("cash") == nil || on("trial") == nil {
		t.Fatal("a module that is on is missing from the snapshot")
	}
	// A trial carries its end, so a tablet that stays offline across it switches the module off by
	// itself (the server has no change to announce when time simply passes). A paid module has none.
	if end := on("trial").TrialEndsAt; end == nil || !end.After(time.Now()) {
		t.Fatalf("a trial must carry its future end, got %v", end)
	}
	if on("cash").TrialEndsAt != nil {
		t.Fatalf("an active module has no trial end, got %v", on("cash").TrialEndsAt)
	}
	if on("old") != nil || on("ended") != nil {
		t.Fatal("a module that is off reached the tablet")
	}
	if find(snap, platform.ChangeEntity, platform.ChangeEntityID(other, "secret")) != nil {
		t.Fatal("a module of another business reached this tablet")
	}

	// Switching one off arrives as an archive, so the tablet drops its components.
	exec(`update business_modules set status = 'disabled' where business_id = $1 and module_key = 'cash'`, biz)
	exec(`insert into change_log (business_id, outlet_id, entity, entity_id, op) values ($1, null, $2, $3, 'upsert')`, biz, platform.ChangeEntity, platform.ChangeEntityID(biz, "cash"))
	page, err := w.svc.Pull(ctx, w.dev, cursor, 500)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Changes) != 1 || page.Changes[0].Op != "archive" || page.Changes[0].EntityID != platform.ChangeEntityID(biz, "cash") || len(page.Changes[0].Data) != 0 {
		t.Fatalf("pull = %+v", page.Changes)
	}

	// The trial runs out. A tablet with no sync in between already knows from trial_ends_at; one that
	// reads the module again (a change was logged) gets an archive, not the stale module.
	exec(`update business_modules set trial_ends_at = now() - interval '1 minute' where business_id = $1 and module_key = 'trial'`, biz)
	exec(`insert into change_log (business_id, outlet_id, entity, entity_id, op) values ($1, null, $2, $3, 'upsert')`, biz, platform.ChangeEntity, platform.ChangeEntityID(biz, "trial"))
	page, err = w.svc.Pull(ctx, w.dev, page.Cursor, 500)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Changes) != 1 || page.Changes[0].Op != "archive" || page.Changes[0].EntityID != platform.ChangeEntityID(biz, "trial") {
		t.Fatalf("pull after the trial ended = %+v", page.Changes)
	}
	_ = uuid.Nil
}

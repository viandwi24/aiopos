package kitchen_test

import (
	"testing"

	"pos/api/internal/modules/kitchen"
	"pos/api/internal/modules/kitchen/api"
	"pos/api/internal/platform/events"
	"pos/api/internal/platform/ext"
	"pos/api/internal/platform/modules"
)

// The manifest is checked by the registry the way main registers it: key, slots, permission and subscriptions.
func TestModuleRegisters(t *testing.T) {
	bus := events.NewBus()
	reg := modules.NewRegistry(bus, ext.NewValidator())
	if err := reg.Register(kitchen.Module()); err != nil {
		t.Fatal(err)
	}
	mf, ok := reg.Get(api.Key)
	if !ok || mf.Name == "" {
		t.Fatalf("manifest: %+v %v", mf, ok)
	}
	for _, slot := range []string{"cashier.nav", "cashier.line_actions", "admin.nav", "owner.home_cards"} {
		if _, ok := mf.UISlots[slot]; !ok {
			t.Errorf("no %s slot: %v", slot, mf.UISlots)
		}
	}
	for _, typ := range []string{"order.saved_open", "order.lines_changed", "order.paid", "order.voided"} {
		got := bus.For(typ)
		if len(got) != 1 || got[0].Module != api.Key {
			t.Errorf("%s subscribers: %+v", typ, got)
		}
	}
}

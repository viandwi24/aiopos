package recipes_test

import (
	"testing"

	"pos/api/internal/modules/recipes"
	"pos/api/internal/modules/recipes/api"
	"pos/api/internal/platform/events"
	"pos/api/internal/platform/ext"
	"pos/api/internal/platform/modules"
)

// The manifest is checked by the registry the way main registers it: key, slots and one
// subscription for the four sales events.
func TestModuleRegisters(t *testing.T) {
	bus := events.NewBus()
	reg := modules.NewRegistry(bus, ext.NewValidator())
	if err := reg.Register(recipes.Module()); err != nil {
		t.Fatal(err)
	}
	mf, ok := reg.Get(api.Key)
	if !ok || mf.Name == "" {
		t.Fatalf("manifest: %+v %v", mf, ok)
	}
	if _, ok := mf.UISlots["owner.home_cards"]; !ok {
		t.Errorf("no owner.home_cards slot: %v", mf.UISlots)
	}
	for _, typ := range []string{"order.paid", "order.voided", "order.line_voided", "refund.created"} {
		if got := bus.For(typ); len(got) != 1 || got[0].Module != api.Key {
			t.Errorf("%s subscribers: %+v", typ, got)
		}
	}
}

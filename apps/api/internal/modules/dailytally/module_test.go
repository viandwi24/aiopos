package dailytally_test

import (
	"testing"

	"pos/api/internal/modules/dailytally"
	"pos/api/internal/modules/dailytally/api"
	"pos/api/internal/platform/events"
	"pos/api/internal/platform/ext"
	"pos/api/internal/platform/modules"
)

// The manifest is checked by the registry the way main registers it: key, slot and subscription.
func TestModuleRegisters(t *testing.T) {
	bus := events.NewBus()
	reg := modules.NewRegistry(bus, ext.NewValidator())
	if err := reg.Register(dailytally.Module()); err != nil {
		t.Fatal(err)
	}
	mf, ok := reg.Get(api.Key)
	if !ok || mf.Name == "" {
		t.Fatalf("manifest: %+v %v", mf, ok)
	}
	if _, ok := mf.UISlots["owner.home_cards"]; !ok {
		t.Errorf("no owner.home_cards slot: %v", mf.UISlots)
	}
	if got := bus.For("order.paid"); len(got) != 1 || got[0].Module != api.Key {
		t.Errorf("order.paid subscribers: %+v", got)
	}
	for _, typ := range []string{"order.voided", "refund.created"} {
		if got := bus.For(typ); len(got) != 0 {
			t.Errorf("%s is not published yet; v1 must not subscribe to it", typ)
		}
	}
}

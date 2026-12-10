package devices

import (
	"strings"
	"testing"

	"pos/api/internal/core/devices/api"
	syncapi "pos/api/internal/core/sync/api"
)

func TestQueueStatus(t *testing.T) {
	for _, c := range []struct {
		name                string
		manual              string
		tnew, tready, tdone int64
		want                string
	}{
		{"no ticket, no call: being prepared", "", 0, 0, 0, QueuePreparing},
		{"a call makes it ready without a ticket", QueueReady, 0, 0, 0, QueueReady},
		{"a call to ready wins over a ticket still cooking", QueueReady, 1, 0, 0, QueueReady},
		{"done leaves the queue even with tickets", QueueDone, 1, 0, 0, ""},
		{"a ticket still new: preparing", "", 1, 1, 0, QueuePreparing},
		{"all live tickets ready: ready", "", 0, 2, 1, QueueReady},
		{"every ticket served: gone", "", 0, 0, 3, ""},
		{"the cashier put it back to preparing", QueuePreparing, 0, 0, 0, QueuePreparing},
	} {
		if got := queueStatus(c.manual, c.tnew, c.tready, c.tdone); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestQueueNumber(t *testing.T) {
	for in, want := range map[string]string{
		"KMG-K1-261206-0042": "K1-0042",
		"KMG-K12-261206-7":   "K12-7",
		"manual":             "manual",
	} {
		if got := queueNumber(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestValidDisplay(t *testing.T) {
	qr := "000201"
	ok := api.DisplayState{Phase: api.PhaseQRIS, QRIS: &qr, Total: 1000, Lines: []api.DisplayLine{{Name: " Kopi​ ", Qty: "1", Total: 1000}}}
	got, err := validDisplay(ok)
	if err != nil || got.Lines[0].Name != "Kopi" {
		t.Fatalf("valid state: %v %+v", err, got)
	}
	cart := ok
	cart.Phase = api.PhaseCart
	if got, _ := validDisplay(cart); got.QRIS != nil {
		t.Error("a QR outside the qris phase must be dropped")
	}
	long := strings.Repeat("q", api.MaxDisplayQRIS+1)
	for name, st := range map[string]api.DisplayState{
		"phase":    {Phase: "x"},
		"no qr":    {Phase: api.PhaseQRIS},
		"negative": {Phase: api.PhaseCart, Total: -1},
		"lines":    {Phase: api.PhaseCart, Lines: make([]api.DisplayLine, api.MaxDisplayLines+1)},
		"long qr":  {Phase: api.PhaseQRIS, QRIS: &long},
	} {
		if _, err := validDisplay(st); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestRoleScopes(t *testing.T) {
	till, kiosk := syncapi.Device{Role: syncapi.RoleCashier}, syncapi.Device{Role: syncapi.RoleKiosk}
	cust, queue := syncapi.Device{Role: syncapi.RoleCustomerDisplay}, syncapi.Device{Role: syncapi.RoleQueueDisplay}
	if !till.AllowedMutation("order.complete") || till.AllowedMutation(syncapi.MutationKioskOrderSubmit) || !till.AllowedEntity("customer") {
		t.Error("the till keeps its rights and does not send kiosk orders")
	}
	if !kiosk.AllowedMutation(syncapi.MutationKioskOrderSubmit) || !kiosk.AllowedMutation("device.heartbeat") ||
		kiosk.AllowedMutation("order.complete") || kiosk.AllowedMutation(syncapi.MutationQueueUpdate) {
		t.Error("the kiosk sends its order and a heartbeat only")
	}
	if !kiosk.AllowedEntity("product") || kiosk.AllowedEntity("customer") || kiosk.AllowedEntity("fnb_kitchen_ticket") || kiosk.AllowedEntity("payment_method") {
		t.Error("the kiosk pulls the menu, not the till's data")
	}
	for _, d := range []syncapi.Device{cust, queue} {
		if d.AllowedMutation("device.heartbeat") || d.AllowedEntity("settings") || d.AllowedEntities() == nil {
			t.Errorf("%s pulls or pushes something", d.Role)
		}
	}
	if kiosk.AllowedEntity("staff") {
		t.Error("the kiosk must never pull staff rows (PIN hashes)")
	}
	none := syncapi.Device{}
	if none.AllowedMutation("order.complete") || none.AllowedEntity("product") || none.AllowedEntities() == nil {
		t.Error("an empty role fails closed")
	}
	if till.AllowedEntities() != nil {
		t.Error("the till has no entity limit")
	}
}

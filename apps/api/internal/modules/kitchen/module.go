// Package kitchen is the module fnb.kitchen (MOD-02, docs/specs/modules/fnb-kitchen.md): kitchen
// tickets per station, made from orders by event subscribers; the kitchen screen reads them through
// sync and changes their status with two mutations. It owns the tables fnb_kitchen_* and changes no
// core table.
package kitchen

import (
	"pos/api/internal/modules/kitchen/api"
	"pos/api/internal/platform/modules"
)

// Events this module reads (events.md section 3).
const (
	eventSavedOpen    = "order.saved_open"
	eventLinesChanged = "order.lines_changed"
	eventPaid         = "order.paid"
	eventVoided       = "order.voided"
)

// Module is what main registers (cmd/api/modules.go).
func Module() modules.Module {
	return modules.Module{
		Manifest: modules.Manifest{
			Key:         api.Key,
			Name:        "Layar dapur",
			Version:     1,
			Permissions: []string{"kitchen.manage"},
			Subscribes:  []string{eventSavedOpen, eventLinesChanged, eventPaid, eventVoided},
			Publishes:   []string{api.EventSentToKitchen, api.EventLineReady, api.EventOrderReady},
			UISlots: map[string]string{
				"cashier.nav":          "KitchenNavItem",
				"cashier.line_actions": "ResendLine",
				"admin.nav":            "KitchenAdminNav",
				"owner.home_cards":     "KitchenWaitCard",
			},
		},
		Subscriptions: []modules.Subscription{
			{Name: "tickets", Types: []string{eventSavedOpen, eventLinesChanged, eventPaid}, Handle: handleOrder},
			{Name: "cancel", Types: []string{eventVoided}, Handle: handleVoided},
		},
	}
}

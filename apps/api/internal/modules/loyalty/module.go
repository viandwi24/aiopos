// Package loyalty is the module loyalty.promo (MOD-05 "Loyalti dan promo", docs/specs/modules/loyalty-promo.md):
// points for customers, member tiers and scheduled promos.
//
// It changes no money maths. Points are earned on order.paid and taken back on refund.created and
// order.voided through an append-only ledger. A promo or redeemed points reach an order only as an
// ordinary discount made by the cashier (reason "modul:..."), priced by sales/money like any other.
package loyalty

import (
	"pos/api/internal/modules/loyalty/api"
	"pos/api/internal/platform/modules"
)

// Module is what main registers (cmd/api/modules.go).
func Module() modules.Module {
	return modules.Module{
		Manifest: modules.Manifest{
			Key:         api.Key,
			Name:        "Loyalti dan promo",
			Version:     1,
			Permissions: []string{"loyalty.manage", "loyalty.redeem", "loyalty.points_bulk"},
			Subscribes:  []string{eventOrderPaid, eventOrderVoided, eventRefundCreated},
			UISlots: map[string]string{
				"cashier.order_header":  "LoyaltyHeader",
				"cashier.payment_panel": "RedeemPanel",
				"admin.nav":             "LoyaltyAdmin",
			},
		},
		// One subscription for all three events: the dispatcher keeps the order per subscriber, so a
		// refund never overtakes the earn of the same order.
		Subscriptions: []modules.Subscription{
			{Name: "points", Types: []string{eventOrderPaid, eventOrderVoided, eventRefundCreated}, Handle: handlePoints},
		},
	}
}

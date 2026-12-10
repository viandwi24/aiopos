// Package recipes is the module fnb.recipes (MOD-03): bahan baku, resep per varian, ingredient stock
// as an append-only ledger, and the cost of goods (HPP) per menu. Spec: docs/specs/modules/fnb-recipes.md.
//
// It reacts to order.paid, order.voided, order.line_voided and refund.created and changes nothing in
// the core. Costs and recipes never reach a device.
package recipes

import (
	"pos/api/internal/modules/recipes/api"
	"pos/api/internal/platform/modules"
)

// Events of the core this module reads (events.md section 3).
const (
	evOrderPaid     = "order.paid"
	evOrderVoided   = "order.voided"
	evOrderLineVoid = "order.line_voided"
	evRefundCreated = "refund.created"
)

// SubscriptionName is stored with each delivery: never rename it.
const SubscriptionName = "consume"

// Module is what main registers (cmd/api/modules.go).
func Module() modules.Module {
	types := []string{evOrderPaid, evOrderVoided, evOrderLineVoid, evRefundCreated}
	return modules.Module{
		Manifest: modules.Manifest{
			Key:         api.Key,
			Name:        "Resep dan bahan baku",
			Version:     1,
			Permissions: []string{"recipes.manage"},
			Subscribes:  types,
			UISlots:     map[string]string{"owner.home_cards": "RecipesLowCard", "admin.nav": "RecipesNavItem"},
		},
		// One subscription for all four events, so the dispatcher keeps the order of a sale, its voids
		// and its refunds (same reason as core/stock).
		Subscriptions: []modules.Subscription{{Name: SubscriptionName, Types: types, Handle: handle}},
	}
}

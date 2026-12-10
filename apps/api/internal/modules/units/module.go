// Package units is the module retail.units (PAR-06 "Satuan dan grosir", docs/specs/modules/retail-units.md): a
// variant sold in more than one unit (pcs, lusin, dus, kg, ons ...) with a conversion factor to its base unit and a
// price per unit, plus wholesale price tiers by quantity.
//
// It changes no money maths: the price of a line is an input of sales/money like any price. Stock stays in the base
// unit: the core takes the quantity as sold, this module adds the conversion as new ledger rows on order.paid and
// refund.created and when the units of a sale arrive (mutation retail.units.lines).
package units

import (
	stockapi "pos/api/internal/core/stock/api"
	"pos/api/internal/modules/units/api"
	"pos/api/internal/platform/modules"
)

// Events of the core this module reads (events.md section 3).
const (
	evOrderPaid     = "order.paid"
	evRefundCreated = "refund.created"
)

// SubscriptionName is stored with each delivery: never rename it.
const SubscriptionName = "stock"

// Module is what main registers (cmd/api/modules.go).
func Module(rec stockapi.UnitStockRecorder) modules.Module {
	types := []string{evOrderPaid, evRefundCreated}
	return modules.Module{
		Manifest: modules.Manifest{
			Key:         api.Key,
			Name:        "Satuan dan grosir",
			Version:     1,
			Permissions: []string{},
			Subscribes:  types,
			UISlots: map[string]string{
				"cashier.product_unit_picker": "UnitPicker",
				"admin.nav":                   "UnitsAdmin",
			},
		},
		// One subscription for both events, so the dispatcher keeps the order of a sale and its refunds.
		Subscriptions: []modules.Subscription{{Name: SubscriptionName, Types: types, Handle: handler(rec)}},
	}
}

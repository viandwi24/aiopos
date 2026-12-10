// Package purchasing is the module inventory.purchasing (MOD-07): suppliers, purchase orders, goods
// receipts that add stock, and hutang supplier (bills and payments). Spec:
// docs/specs/modules/inventory-purchasing.md.
//
// It reacts to no event: it announces purchase.received and supplier_payment.created, which the
// accounting module (MOD-09) reads. Stock is written through core/stock/api; ingredients (module
// fnb.recipes) through a port cmd/api wires. Costs never reach a device.
package purchasing

import (
	"pos/api/internal/modules/purchasing/api"
	"pos/api/internal/platform/modules"
)

// Module is what main registers (cmd/api/modules.go).
func Module() modules.Module {
	return modules.Module{
		Manifest: modules.Manifest{
			Key:         api.Key,
			Name:        "Pembelian dan supplier",
			Version:     1,
			Permissions: []string{"purchasing.manage"},
			Publishes:   []string{api.EventReceived, api.EventPaymentCreated, api.EventReturnSent},
			UISlots:     map[string]string{"owner.home_cards": "PurchasingDueCard", "admin.nav": "PurchasingNavItem"},
		},
	}
}

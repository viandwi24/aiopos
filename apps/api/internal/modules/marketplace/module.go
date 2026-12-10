// Package marketplace is the module sales.marketplace (MOD-11 Marketplace): keep the stock shown on marketplace
// listings (Tokopedia, Shopee, TikTok Shop style) in step with the till, and take marketplace orders into the
// stock ledger. Spec: docs/specs/modules/sales-marketplace.md.
//
// Stock changes of the core (stock.movement_recorded) queue one debounced, idempotent push per mapped listing;
// a worker on internal/platform/jobs sends the available quantity (on hand minus the owner's buffer) with retry
// and backoff. Marketplace orders arrive by signed webhook and write ledger rows through the stock public API;
// they are never POS orders (ADR-0007). No partner contract exists, so only a mock provider is built.
package marketplace

import (
	"pos/api/internal/modules/marketplace/api"
	"pos/api/internal/platform/modules"
)

// Module is what main registers (cmd/api/modules.go).
func Module() modules.Module {
	return modules.Module{
		Manifest: modules.Manifest{
			Key:         api.Key,
			Name:        "Marketplace",
			Version:     1,
			Permissions: []string{api.PermManage},
			Subscribes:  []string{api.EventStockMovement},
			Publishes:   []string{api.EventOrderReceived, api.EventOrderCancelled},
			UISlots:     map[string]string{"admin.nav": "MarketplaceAdmin"},
		},
		Subscriptions: []modules.Subscription{{Name: "stock_push", Types: []string{api.EventStockMovement}, Handle: handleStockMovement}},
	}
}

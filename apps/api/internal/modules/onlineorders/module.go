// Package onlineorders is the module sales.online_orders (MOD-06 Pesanan online): orders from ojek-online apps
// (GoFood, GrabFood, ShopeeFood style) in one list. Spec: docs/specs/modules/sales-online-orders.md.
//
// It works by hand first: the cashier tags an order with a channel (a link row of the module, never a column or
// ext of orders: ADR-0007), the channel's own price list is applied as the line price when an item is added
// (no core money change), and the admin reads "Penjualan per kanal" with the owner's own commission estimate.
// Real partner integrations need contracts that do not exist, so only a mock provider and a signed webhook are
// built (provider/): an incoming order waits as "pending" until a cashier accepts it.
package onlineorders

import (
	"pos/api/internal/modules/onlineorders/api"
	"pos/api/internal/platform/modules"
)

// Module is what main registers (cmd/api/modules.go).
func Module() modules.Module {
	return modules.Module{
		Manifest: modules.Manifest{
			Key:         api.Key,
			Name:        "Pesanan online",
			Version:     1,
			Permissions: []string{api.PermManage, api.PermAccept},
			UISlots: map[string]string{
				"cashier.nav":           "OnlineInboxNavItem",
				"cashier.order_header":  "ChannelChip",
				"cashier.payment_panel": "ChannelPayButton",
				"admin.nav":             "OnlineOrdersAdmin",
			},
		},
	}
}

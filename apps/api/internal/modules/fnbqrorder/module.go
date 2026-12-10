// Package fnbqrorder is the module fnb.qr_order (MOD-04 Pesan lewat QR): a guest scans the QR on a table,
// sees the menu on a public page and sends an order; the cashier accepts it with one tap and it becomes
// a normal open bill. Spec: docs/specs/modules/fnb-qr-order.md.
//
// The module owns fnb_qr_settings, fnb_qr_tables (the token of each table's QR), fnb_qr_orders and
// fnb_qr_order_lines (the requests with prices frozen from the catalog by the server). It changes no
// core table: a waiting request is not an order. Accepting is done by the cashier device, which saves
// the bill with order.save_open and then tells the server with the mutation fnb.qr_order.resolve.
package fnbqrorder

import (
	"pos/api/internal/modules/fnbqrorder/api"
	"pos/api/internal/platform/modules"
)

// Module is what main registers (cmd/api/modules.go).
func Module() modules.Module {
	return modules.Module{
		Manifest: modules.Manifest{
			Key:         api.Key,
			Name:        "Pesan lewat QR",
			Version:     1,
			DependsOn:   []string{api.DependsOn},
			Permissions: []string{api.PermManage, api.PermConfirm, api.PermAvailability},
			Subscribes:  []string{EventTableChanged, EventIntentCaptured, EventIntentClosed},
			UISlots: map[string]string{
				"cashier.nav":       "QrOrdersNavItem",
				"cashier.bill_list": "QrPendingList",
				"admin.nav":         "QrOrderAdminNav",
			},
		},
		Subscriptions: []modules.Subscription{
			{Name: "renew_token", Types: []string{EventTableChanged}, Handle: handleTableChanged},
			{Name: "intent_paid", Types: []string{EventIntentCaptured, EventIntentClosed}, Handle: handleIntent},
		},
	}
}

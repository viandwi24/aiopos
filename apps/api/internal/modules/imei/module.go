// Package imei is the module retail.imei (PAR-20 "IMEI dan nomor seri", docs/specs/modules/retail-imei.md): a variant
// flagged serialized is sold one numbered unit at a time. A serial is unique per business, a serial that was sold
// cannot be sold again until a refund returns it, and the history of each unit (received, sold, returned) is kept.
//
// It changes no money maths and no core stock row: the core sells the quantity as usual, this module records which
// numbers left with it (mutation retail.imei.lines, right after order.complete) and frees them again on refund.created.
package imei

import (
	"pos/api/internal/modules/imei/api"
	"pos/api/internal/platform/modules"
)

// Events of the core this module reads (events.md section 3).
const evRefundCreated = "refund.created"

// SubscriptionName is stored with each delivery: never rename it.
const SubscriptionName = "refund"

// Module is what main registers (cmd/api/modules.go).
func Module() modules.Module {
	return modules.Module{
		Manifest: modules.Manifest{
			Key:         api.Key,
			Name:        "IMEI dan nomor seri",
			Version:     1,
			Permissions: []string{"imei.manage"},
			Subscribes:  []string{evRefundCreated},
			UISlots: map[string]string{
				"cashier.line_actions": "SerialPicker",
				"admin.nav":            "ImeiAdmin",
			},
		},
		Subscriptions: []modules.Subscription{{Name: SubscriptionName, Types: []string{evRefundCreated}, Handle: refundHandler}},
	}
}

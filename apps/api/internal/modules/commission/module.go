// Package commission is the module staff.commission (PAR-09, docs/specs/modules/staff-commission.md):
// commission per staff member as a report. The owner puts staff in groups, sets a rate per group, per
// category or per product, and reads what each staff member earned over a period.
//
// Money is not touched: nothing here reaches an order, a shift, the cash drawer or the journal. The
// ledger is written by subscribers of order.paid and refund.created, never changed, and a refund is a new
// negative row on the day of the refund (ADR-0007).
package commission

import (
	"pos/api/internal/modules/commission/api"
	"pos/api/internal/platform/modules"
)

// Module is what main registers (cmd/api/modules.go).
func Module() modules.Module {
	return modules.Module{
		Manifest: modules.Manifest{
			Key:         api.Key,
			Name:        "Komisi staf",
			Version:     1,
			Permissions: []string{"commission.manage"},
			Subscribes:  []string{eventOrderPaid, eventRefundCreated},
			UISlots:     map[string]string{"admin.nav": "CommissionAdmin"},
		},
		Subscriptions: []modules.Subscription{
			{Name: "ledger", Types: []string{eventOrderPaid, eventRefundCreated}, Handle: handleLedger},
		},
	}
}

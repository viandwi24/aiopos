// Package accounting is the module finance.accounting (MOD-09 Akuntansi): a double-entry journal that
// follows sales, refunds, cash, kasbon and purchases by itself, a chart of accounts the owner can edit,
// and the reports built on it (jurnal, buku besar, laba rugi, neraca sederhana) with export.
// Spec: docs/specs/modules/finance-accounting.md.
//
// It changes nothing in the core. Entries are written by an idempotent subscriber and by backfill from
// the same posting rules; an entry is never changed or deleted, a correction is a reversing entry. The
// cost of goods comes from the server-side cost_snapshot of order lines and never reaches a device.
package accounting

import (
	"pos/api/internal/modules/accounting/api"
	"pos/api/internal/platform/modules"
)

// Module is what main registers (cmd/api/modules.go).
func Module() modules.Module {
	return modules.Module{
		Manifest: modules.Manifest{
			Key:         api.Key,
			Name:        "Akuntansi",
			Version:     1,
			Permissions: []string{"accounting.view", "accounting.manage"},
			Subscribes:  eventTypes,
			UISlots:     map[string]string{"admin.nav": "AccountingNavItem"},
		},
		Subscriptions: []modules.Subscription{{Name: SubscriptionName, Types: eventTypes, Handle: handle}},
	}
}

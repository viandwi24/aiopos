// Package pitiown is the module payments.piti_own ("Piti milik sendiri", CORE-38, ADR-0023): a business uses its own
// Piti account (its own API key and webhook secret) instead of the platform's sub-merchant. It is only a switch:
// the keys, the connection test, the webhook address and the provider "piti_own" live in core/payments, because the
// provider has to sit in the same registry and charge flow as every other (docs/architecture/payments.md section 6).
// The module being on is what core/payments checks (409 module_not_active on the admin endpoints, and a QRIS charge
// routed to piti_own is refused with a clear message while it is off). Spec: docs/specs/modules/payments-piti-own.md.
package pitiown

import (
	payments "pos/api/internal/core/payments/api"
	"pos/api/internal/platform/modules"
)

// Module is what main registers (cmd/api/modules.go). It subscribes to nothing and owns no table.
func Module() modules.Module {
	return modules.Module{
		Manifest: modules.Manifest{
			Key:         payments.ModulePitiOwn,
			Name:        "Piti milik sendiri",
			Version:     1,
			Permissions: []string{},
			UISlots:     map[string]string{"admin.settings": "PitiOwnSettings"},
		},
	}
}

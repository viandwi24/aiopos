// Package broadcast is the module crm.broadcast (MOD-10 "Broadcast WhatsApp", docs/specs/modules/crm-broadcast.md):
// promo messages to customer segments, only with consent.
//
// Consent first: a customer who never opted in is never a recipient, never gets a wa.me link and is never sent to;
// an opt-out takes effect at once. A real WhatsApp Business provider needs a BSP contract and approved templates,
// so only a mock provider (signed webhook) and a manual wa.me mode exist. The module reads customers and orders
// through its own queries and changes no core row (ADR-0007).
package broadcast

import (
	"pos/api/internal/modules/broadcast/api"
	"pos/api/internal/platform/modules"
)

// Module is what main registers (cmd/api/modules.go).
func Module() modules.Module {
	return modules.Module{
		Manifest: modules.Manifest{
			Key:         api.Key,
			Name:        "Broadcast WhatsApp",
			Version:     1,
			Permissions: []string{api.PermManage, api.PermConsent},
			UISlots: map[string]string{
				"admin.nav": "BroadcastAdmin",
			},
		},
	}
}

// Package pricetypes is the module retail.price_types (PAR-07 "Tipe pelanggan dan harga",
// docs/specs/modules/retail-price-types.md): customer types (Umum, Reseller, Grosir, Member) and a price per
// type per variant.
//
// It changes no money maths. A customer has at most one type; when the cashier picks a customer, the lines
// take the type's price as their unit price (computeOrder and sales/money stay the one place that adds money
// up). The server compares a paid sale's lines with the type's prices (mutation retail.price_types.tag) and
// files a review item when they differ.
package pricetypes

import (
	"pos/api/internal/modules/pricetypes/api"
	"pos/api/internal/platform/modules"
)

// Module is what main registers (cmd/api/modules.go).
func Module() modules.Module {
	return modules.Module{
		Manifest: modules.Manifest{
			Key:     api.Key,
			Name:    "Tipe pelanggan dan harga",
			Version: 1,
			// No permission of its own: types and prices are catalog.manage, a customer's type is customer.manage.
			UISlots: map[string]string{
				"cashier.order_header": "PriceTypeChip",
				"admin.nav":            "PriceTypesAdmin",
			},
		},
	}
}

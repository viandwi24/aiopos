package billing

import (
	"pos/api/internal/core/billing/api"
)

// QuoteBundle prices a bundle: unitPrice (Tumbuh, per outlet per month) x outlets x months, less the discount in
// basis points, rounded half up to a whole rupiah (PAR-23). There is no default discount or price: the caller
// passes the platform admin's numbers, or does not call at all.
func QuoteBundle(unitPrice int64, outlets, months, discountBP int) api.BundleQuote {
	list := unitPrice * int64(outlets) * int64(months)
	discount := (list*int64(discountBP) + 5000) / 10000
	total := list - discount
	perMonth := total
	if months > 0 {
		perMonth = (total + int64(months)/2) / int64(months)
	}
	return api.BundleQuote{Outlets: outlets, List: list, Discount: discount, Total: total, PerMonth: perMonth}
}

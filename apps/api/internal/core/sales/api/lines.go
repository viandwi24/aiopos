package api

import (
	"encoding/json"

	platformapi "pos/api/internal/core/platform/api"
	"pos/api/internal/core/sales/money"
)

// PricedLine is one line a module wants priced: the server's own unit price and options, a whole quantity.
type PricedLine struct {
	UnitPrice      int64
	ModifiersTotal int64
	Qty            int64
	TaxExempt      bool
	// FeeFlag is the product's own fee flag, read by the module from the catalog (never from the guest).
	FeeFlag bool
}

// LineTotals prices lines with the one order calculation (sales/money, hard rule 2): the gross of each line
// and their sum. No tax, service or discount; those are added when the bill is paid.
func LineTotals(lines []PricedLine) (gross []int64, subtotal int64) {
	in := make([]money.LineInput, len(lines))
	for i, l := range lines {
		in[i] = money.LineInput{UnitPrice: l.UnitPrice, ModifiersTotal: l.ModifiersTotal, QtyMilli: l.Qty * 1000, TaxExempt: l.TaxExempt, FeeFlag: l.FeeFlag}
	}
	res := money.Compute(money.OrderInput{Lines: in})
	gross = make([]int64, len(res.Lines))
	for i := range res.Lines {
		gross[i] = res.Lines[i].Gross
	}
	return gross, res.Subtotal
}

// Rates are the business rates a module needs to quote a total for lines it priced (a guest who pays before
// the cashier has seen the order, PAR-11). They are the settings of the business now; the sale the till writes
// later copies the rates it has at that time.
type Rates struct {
	TaxRateBP          int64
	TaxInclusive       bool
	TaxIncludesService bool
	ServiceChargeBP    int64
	// ServiceApplies: the order type pays service charge (a dine-in order when the business lists dine_in).
	ServiceApplies bool
	RoundingMode   string
	RoundingUnit   int64
	// Taxes is the full list of named taxes when the business has more than one (PAR-16): the default tax first,
	// then the extra ones; nil means the single tax of TaxRateBP. Fees are the extra fees that apply to the order
	// being quoted (already chosen for its type).
	Taxes []NamedTax
	Fees  []NamedFee
}

// NamedTax is one tax of Rates.Taxes.
type NamedTax struct {
	Name     string
	RateBP   int64
	Compound bool
}

// NamedFee is one extra fee of Rates.Fees.
type NamedFee struct {
	Name    string
	Kind    string
	Value   int64
	Taxable bool
	// AfterRounding: added after the rounding of the rest and never taxed (the shipping fee of a shop order).
	AfterRounding bool
	// AppliesTo "product_flag": the fee is for flagged products only. A module that prices lines itself (QR order,
	// online shop) marks no line, so such a fee is 0 there (PAR-16).
	AppliesTo string
}

// ChargesOf turns the settings into the taxes and fees of Rates for an order of this type ("" = no type). With no
// extra tax Taxes stays nil, so a business with one tax is quoted exactly as before.
func ChargesOf(st platformapi.BusinessSettings, orderType string) ([]NamedTax, []NamedFee) {
	var taxes []NamedTax
	if len(st.ExtraTaxes) > 0 {
		if st.TaxRateBP > 0 {
			taxes = append(taxes, NamedTax{Name: st.TaxName, RateBP: int64(st.TaxRateBP)})
		}
		for _, t := range st.ExtraTaxes {
			taxes = append(taxes, NamedTax{Name: t.Name, RateBP: int64(t.RateBP), Compound: t.Compound})
		}
	}
	var fees []NamedFee
	for _, f := range st.Fees {
		if money.FeeApplies(orderType, f.OrderTypes) {
			fees = append(fees, NamedFee{Name: f.Name, Kind: f.Kind, Value: f.Value, Taxable: f.Taxable, AppliesTo: f.AppliesTo})
		}
	}
	return taxes, fees
}

// PricingJSON is the pricing block a till copies onto a bill (the cashier's `Pricing`, CORE-13 rule 6) that reproduces
// this quote exactly: a guest paid the quoted total, so the bill must be priced with the same rates, not with the
// settings the owner may have changed since (PAR-16, PAR-11).
func (r Rates) PricingJSON() json.RawMessage {
	types := []string{}
	if r.ServiceApplies {
		types = []string{"dine_in", "takeaway", "delivery"}
	}
	out := map[string]any{
		"tax_rate_bp": r.TaxRateBP, "tax_inclusive": r.TaxInclusive, "tax_includes_service": r.TaxIncludesService,
		"service_charge_bp": r.ServiceChargeBP, "service_order_types": types,
		"rounding_mode": r.RoundingMode, "rounding_unit": r.RoundingUnit,
	}
	if len(r.Taxes) > 0 {
		list := make([]map[string]any, len(r.Taxes))
		for i, t := range r.Taxes {
			list[i] = map[string]any{"name": t.Name, "rate_bp": t.RateBP, "compound": t.Compound}
		}
		out["taxes"] = list
	}
	if len(r.Fees) > 0 {
		list := make([]map[string]any, len(r.Fees))
		for i, f := range r.Fees {
			list[i] = map[string]any{"name": f.Name, "kind": f.Kind, "value": f.Value, "taxable": f.Taxable, "order_types": []string{}}
			if f.AfterRounding {
				list[i]["after_rounding"] = true
			}
			if f.AppliesTo != "" {
				list[i]["applies_to"] = f.AppliesTo
			}
		}
		out["fees"] = list
	}
	raw, _ := json.Marshal(out)
	return raw
}

// Quote is the total of priced lines with service charge, tax and rounding.
type Quote struct {
	Subtotal, ServiceCharge, Tax, Rounding, Total int64
	// Fee is the sum of the extra fees (PAR-16), part of Total.
	Fee int64
}

// QuoteOrder totals lines with the one order calculation (sales/money, hard rule 2), no discount.
func QuoteOrder(lines []PricedLine, r Rates) Quote {
	in := make([]money.LineInput, len(lines))
	for i, l := range lines {
		in[i] = money.LineInput{UnitPrice: l.UnitPrice, ModifiersTotal: l.ModifiersTotal, QtyMilli: l.Qty * 1000, TaxExempt: l.TaxExempt, FeeFlag: l.FeeFlag}
	}
	oi := money.OrderInput{
		Lines: in, ServiceChargeBP: r.ServiceChargeBP, ServiceApplies: r.ServiceApplies, TaxIncludesService: r.TaxIncludesService,
		TaxRateBP: r.TaxRateBP, TaxInclusive: r.TaxInclusive, RoundingMode: r.RoundingMode, RoundingUnit: r.RoundingUnit,
	}
	for _, t := range r.Taxes {
		oi.Taxes = append(oi.Taxes, money.TaxInput{RateBP: t.RateBP, Compound: t.Compound})
	}
	for _, f := range r.Fees {
		oi.Fees = append(oi.Fees, money.FeeInput{Kind: f.Kind, Value: f.Value, Taxable: f.Taxable, AfterRounding: f.AfterRounding, FlagOnly: f.AppliesTo == "product_flag"})
	}
	res := money.Compute(oi)
	return Quote{Subtotal: res.Subtotal, ServiceCharge: res.ServiceChargeTotal, Tax: res.TaxTotal, Rounding: res.Rounding, Total: res.Total, Fee: res.FeeTotal}
}

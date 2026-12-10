package sales

import (
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	"pos/api/internal/core/sales/money"
)

// Several taxes and extra fees (PAR-16, docs/specs/sales.md CORE-13 "Pajak ganda dan biaya tambahan").
//
// An order copies the taxes and fees it was priced with (like the rates, CORE-13 rule 6): the device sends them
// in order.taxes and order.fees, an open bill keeps them in orders.ext, and the server computes every figure with
// core/sales/money from that copy, never from the settings of the moment. Both lists are absent for a business
// with one tax and no fee: nothing below runs, and the order is computed exactly as before.

// taxSnap is one tax of the copy. It includes the default tax (named by the settings), so a copy lists
// every tax of the order in the order they are computed.
type taxSnap struct {
	Name     string `json:"name"`
	RateBP   int64  `json:"rate_bp"`
	Compound bool   `json:"compound,omitempty"`
}

// feeSnap is one extra fee of the copy. OrderTypes empty: every order.
type feeSnap struct {
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Value   int64  `json:"value"`
	Taxable bool   `json:"taxable,omitempty"`
	// AfterRounding: added after the rounding of the rest, never taxed (the shipping fee of a shop order).
	AfterRounding bool     `json:"after_rounding,omitempty"`
	OrderTypes    []string `json:"order_types,omitempty"`
	// AppliesTo is "product_flag" for a fee that applies only to lines of flagged products; empty is every line (PAR-16).
	AppliesTo string `json:"applies_to,omitempty"`
}

// appliesProductFlag is feeSnap.AppliesTo of a fee that applies only to lines of flagged products.
const appliesProductFlag = "product_flag"

const (
	maxTaxes = 6 // the default tax and up to 5 extra
	maxFees  = 10
)

// charges is the copy of an order: its taxes and its extra fees.
type charges struct {
	Taxes []taxSnap
	Fees  []feeSnap
}

func (c charges) empty() bool { return len(c.Taxes) == 0 && len(c.Fees) == 0 }

// validate checks a copy that came from a device.
func (c charges) validate() string {
	if len(c.Taxes) > maxTaxes || len(c.Fees) > maxFees {
		return "Terlalu banyak pajak atau biaya tambahan."
	}
	for _, t := range c.Taxes {
		if n := utf8.RuneCountInString(strings.TrimSpace(t.Name)); n < 1 || n > 40 {
			return "Nama pajak 1 sampai 40 karakter."
		}
		if t.RateBP < 0 || t.RateBP > 10000 {
			return "Tarif pajak harus 0 sampai 10000 poin dasar."
		}
	}
	for _, f := range c.Fees {
		if n := utf8.RuneCountInString(strings.TrimSpace(f.Name)); n < 1 || n > 40 {
			return "Nama biaya 1 sampai 40 karakter."
		}
		switch {
		case f.Kind == "percent" && f.Value >= 0 && f.Value <= 10000:
		case f.Kind == "amount" && f.Value >= 0 && f.Value <= 1_000_000_000:
		default:
			return "Biaya tambahan tidak valid."
		}
		if f.AppliesTo != "" && f.AppliesTo != appliesProductFlag {
			return "Biaya tambahan tidak valid."
		}
		for _, t := range f.OrderTypes {
			if !slices.Contains([]string{"dine_in", "takeaway", "delivery"}, t) {
				return "Jenis pesanan biaya tidak dikenal."
			}
		}
	}
	return ""
}

// fees is the fees that apply to an order of this type (nil type: an order without one).
func (c charges) fees(orderType *string) []feeSnap {
	var out []feeSnap
	for _, f := range c.Fees {
		t := ""
		if orderType != nil {
			t = *orderType
		}
		if money.FeeApplies(t, f.OrderTypes) {
			out = append(out, f)
		}
	}
	return out
}

// apply puts the copy into a money input. With no copy the input stays the single-tax one of TaxRateBP.
func (c charges) apply(in *money.OrderInput, orderType *string) {
	if len(c.Taxes) > 0 {
		in.Taxes = make([]money.TaxInput, len(c.Taxes))
		for i, t := range c.Taxes {
			in.Taxes[i] = money.TaxInput{RateBP: t.RateBP, Compound: t.Compound}
		}
	}
	for _, f := range c.fees(orderType) {
		in.Fees = append(in.Fees, money.FeeInput{Kind: f.Kind, Value: f.Value, Taxable: f.Taxable, AfterRounding: f.AfterRounding, FlagOnly: f.AppliesTo == appliesProductFlag})
	}
}

// chargeLine is one tax or fee of orders.charges / refunds.charges with its amount.
type chargeLine struct {
	Name     string `json:"name,omitempty"`
	RateBP   int64  `json:"rate_bp,omitempty"`
	Compound bool   `json:"compound,omitempty"`
	Kind     string `json:"kind,omitempty"`
	Value    int64  `json:"value,omitempty"`
	Taxable  bool   `json:"taxable,omitempty"`
	// AppliesTo, fees only: "product_flag" when the fee applies to flagged lines only (refunds spread it over those).
	AppliesTo string `json:"applies_to,omitempty"`
	Base      int64  `json:"base,omitempty"` // taxes only: the base the tax was computed on
	Amount    int64  `json:"amount"`
}

// chargeDetail is the JSON of orders.charges and refunds.charges.
type chargeDetail struct {
	Taxes []chargeLine `json:"taxes,omitempty"`
	Fees  []chargeLine `json:"fees,omitempty"`
}

// detail is orders.charges: the amount of each tax and fee as computed ('{}' without any).
func (c charges) detail(res money.OrderResult, orderType *string) []byte {
	var d chargeDetail
	if len(res.TaxLines) == len(c.Taxes) {
		for i, t := range c.Taxes {
			d.Taxes = append(d.Taxes, chargeLine{Name: t.Name, RateBP: t.RateBP, Compound: t.Compound, Base: res.TaxBases[i], Amount: res.TaxLines[i]})
		}
	}
	fees := c.fees(orderType)
	if len(res.FeeLines) == len(fees) {
		for i, f := range fees {
			d.Fees = append(d.Fees, chargeLine{Name: f.Name, Kind: f.Kind, Value: f.Value, Taxable: f.Taxable, AppliesTo: f.AppliesTo, Amount: res.FeeLines[i]})
		}
	}
	raw, _ := json.Marshal(d)
	return raw
}

func readDetail(raw []byte) chargeDetail {
	var d chargeDetail
	_ = json.Unmarshal(raw, &d)
	return d
}

func amountsOf(lines []chargeLine) []int64 {
	if len(lines) == 0 {
		return nil
	}
	out := make([]int64, len(lines))
	for i, l := range lines {
		out[i] = l.Amount
	}
	return out
}

// refundDetail is refunds.charges: what one refund gave back of each tax and fee, named like the order's
// (PAR-16). '{}' for an order with one tax and no fee.
func refundDetail(order chargeDetail, res money.RefundResult) []byte {
	var d chargeDetail
	if len(res.TaxParts) == len(order.Taxes) {
		for i, t := range order.Taxes {
			d.Taxes = append(d.Taxes, chargeLine{Name: t.Name, Amount: res.TaxParts[i]})
		}
	}
	if len(res.FeeParts) == len(order.Fees) {
		for i, f := range order.Fees {
			d.Fees = append(d.Fees, chargeLine{Name: f.Name, Amount: res.FeeParts[i]})
		}
	}
	raw, _ := json.Marshal(d)
	return raw
}

// hasFlagFee reports whether any fee applies to flagged products only, the one case where a line's fee_flag moves money.
func hasFlagFee(fees []feeSnap) bool {
	for _, f := range fees {
		if f.AppliesTo == appliesProductFlag {
			return true
		}
	}
	return false
}

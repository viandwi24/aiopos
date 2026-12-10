package money

// Refund amounts (CORE-24, docs/architecture/data-model.md section 4.3). Mirrors refundOrder and
// splitRefund in packages/contracts/src/money/refund.ts; contract: the "refunds" steps of the money
// vectors (V11 on).
//
// Every figure is computed cumulatively: what has been refunded of a line, of the service charge
// and of the tax after this refund, minus what was refunded before. So the last refund of a line
// (or of the order) takes exactly the remainder and no Rp1 is ever left behind or refunded twice.
//
// The order's rounding is spread over the lines in proportion to their net, like the order
// discount (Allocate: largest remainder, ties to the earlier line), and each refund gives back the
// share of what it refunds (ADR 0021). A partial refund can then never pass what is left to refund,
// even when the rounding was negative, and refunding every line gives back exactly the paid total.

// RefundLine is one active line of a paid order, with what was refunded of it before and the
// quantity to refund now (0: not part of this refund).
type RefundLine struct {
	Net              int64 `json:"net"`       // order_lines.net: after both discounts
	QtyMilli         int64 `json:"qty_milli"` // the line's quantity in thousandths
	TaxExempt        bool  `json:"tax_exempt"`
	FeeFlag          bool  `json:"fee_flag,omitempty"` // order_lines.fee_flag: the line carried the product fee flag (PAR-16)
	RefundedQtyMilli int64 `json:"refunded_qty_milli"` // refunded before
	RefundedAmount   int64 `json:"refunded_amount"`    // refunded before (refund_lines.amount)
	QtyMilliNow      int64 `json:"qty_milli_now"`      // to refund now; RefundedQtyMilli+QtyMilliNow <= QtyMilli
}

// RefundInput is the order as paid and its earlier refunds.
type RefundInput struct {
	Lines           []RefundLine `json:"lines"`
	ServiceCharge   int64        `json:"service_charge_total"` // orders.service_charge_total
	Tax             int64        `json:"tax_total"`            // orders.tax_total
	Rounding        int64        `json:"rounding"`             // orders.rounding, may be negative
	TaxInclusive    bool         `json:"tax_inclusive"`
	RefundedService int64        `json:"refunded_service_charge"` // sum of refunds.service_charge before
	RefundedTax     int64        `json:"refunded_tax"`            // sum of refunds.tax before
	// Per-fee and per-tax amounts of the order (PAR-16: orders.fee_detail, orders.tax_detail) and
	// what earlier refunds gave back of each (refunds.fee_detail, refunds.tax_detail), in the same
	// order. Empty for an order with a single tax and no extra fee (every order before PAR-16).
	FeeAmounts []int64 `json:"fee_amounts,omitempty"`
	// FeeFlagOnly says per fee (same order as FeeAmounts) that it applies to flagged lines only (applies_to
	// "product_flag"): it is given back in proportion to the value refunded of the flagged lines, not of every line.
	FeeFlagOnly        []bool  `json:"fee_flag_only,omitempty"`
	RefundedFeeAmounts []int64 `json:"refunded_fee_amounts,omitempty"`
	TaxAmounts         []int64 `json:"tax_amounts,omitempty"`
	RefundedTaxAmounts []int64 `json:"refunded_tax_amounts,omitempty"`
}

// RefundLineResult is what one line gives back now: its value, and the tax inside or on top of it.
type RefundLineResult struct {
	Amount int64 `json:"amount"`
	Tax    int64 `json:"tax"`
}

// RefundResult is one refund. Total is the money that goes back to the customer: the line values,
// the service charge, the tax when it was added on top, and the rounding share of what is refunded. Full is true when after it every line is refunded entirely.
type RefundResult struct {
	Lines         []RefundLineResult `json:"lines"`
	LinesAmount   int64              `json:"lines_amount"`
	ServiceCharge int64              `json:"service_charge"`
	Tax           int64              `json:"tax"`
	// FeeTotal is what comes back of the extra fees (part of Total); FeeParts and TaxParts say how
	// it splits per fee and per tax, in the input's order. Set only when the input has the amounts.
	FeeTotal int64   `json:"fee_total,omitempty"`
	FeeParts []int64 `json:"fee_parts,omitempty"`
	TaxParts []int64 `json:"tax_parts,omitempty"`
	Rounding int64   `json:"rounding"`
	Total    int64   `json:"total"`
	Full     bool    `json:"full"`
}

// Refund computes one refund. The caller checks the quantities first (nothing negative, never more
// than the line has left); Refund trusts them.
func Refund(in RefundInput) RefundResult {
	n := len(in.Lines)
	res := RefundResult{Lines: make([]RefundLineResult, n), Full: true}
	var all, after, taxBase, taxAfter, allBase, allAfter, flagAll, flagAfter int64
	amounts := make([]int64, n)
	for i, l := range in.Lines {
		cum := l.RefundedQtyMilli + l.QtyMilliNow
		target := l.Net
		if cum < l.QtyMilli {
			res.Full = false
			target = RHU(l.Net, cum, l.QtyMilli)
		}
		if l.QtyMilliNow > 0 {
			amounts[i] = max(target-l.RefundedAmount, 0)
		}
		res.Lines[i].Amount = amounts[i]
		res.LinesAmount += amounts[i]
		got := l.RefundedAmount + amounts[i]
		all += l.Net
		after += got
		if l.FeeFlag {
			flagAll += l.Net
			flagAfter += got
		}
		if !l.TaxExempt {
			taxBase += l.Net
			taxAfter += got
		}
	}
	allBase, allAfter = all, after

	// Service charge: in proportion to the value of the lines refunded so far.
	if all > 0 {
		res.ServiceCharge = max(RHU(in.ServiceCharge, after, all)-in.RefundedService, 0)
	} else if res.Full {
		res.ServiceCharge = max(in.ServiceCharge-in.RefundedService, 0)
	}

	// Extra fees: like the service charge, each in proportion to the value of the lines refunded so
	// far; the refund that completes the order takes what is left.
	if len(in.FeeAmounts) > 0 {
		res.FeeParts = make([]int64, len(in.FeeAmounts))
		for i, fee := range in.FeeAmounts {
			var before int64
			if i < len(in.RefundedFeeAmounts) {
				before = in.RefundedFeeAmounts[i]
			}
			a, b := all, after // the lines the fee is spread over: every line, or the flagged ones
			if i < len(in.FeeFlagOnly) && in.FeeFlagOnly[i] {
				a, b = flagAll, flagAfter
			}
			switch {
			case a > 0:
				res.FeeParts[i] = max(RHU(fee, b, a)-before, 0)
			case res.Full:
				res.FeeParts[i] = max(fee-before, 0)
			}
			res.FeeTotal += res.FeeParts[i]
		}
	}

	// Tax: in proportion to the taxable value refunded so far (every line when none is taxable, as
	// when only the service charge was taxed).
	weights := make([]int64, n)
	if taxBase == 0 {
		taxBase, taxAfter = allBase, allAfter
		copy(weights, amounts)
	} else {
		for i, l := range in.Lines {
			if !l.TaxExempt {
				weights[i] = amounts[i]
			}
		}
	}
	switch {
	case res.Full:
		res.Tax = max(in.Tax-in.RefundedTax, 0)
	case taxBase > 0:
		res.Tax = max(RHU(in.Tax, taxAfter, taxBase)-in.RefundedTax, 0)
	}
	for i, t := range Allocate(res.Tax, weights) {
		res.Lines[i].Tax = t
	}
	// Per tax: the refund's tax shared over what is left of each tax (largest remainder). A refund
	// never passes what is left of a tax, and the refund that takes it all takes exactly the rest.
	if len(in.TaxAmounts) > 0 {
		left := make([]int64, len(in.TaxAmounts))
		for i, t := range in.TaxAmounts {
			left[i] = t
			if i < len(in.RefundedTaxAmounts) {
				left[i] -= in.RefundedTaxAmounts[i]
			}
			left[i] = max(left[i], 0)
		}
		res.TaxParts = Allocate(res.Tax, left)
	}

	// Rounding: each line's share of the order's rounding, by quantity refunded so far. The share
	// refunded before follows from RefundedQtyMilli alone, so no stored state is needed.
	// With no line value to spread it over, it goes back with the refund that completes the order.
	if allBase > 0 {
		share := AllocateSigned(in.Rounding, nets(in.Lines))
		for i, l := range in.Lines {
			if l.QtyMilliNow > 0 {
				res.Rounding += qtyShare(share[i], l.RefundedQtyMilli+l.QtyMilliNow, l.QtyMilli) -
					qtyShare(share[i], l.RefundedQtyMilli, l.QtyMilli)
			}
		}
	} else if res.Full {
		res.Rounding = in.Rounding
	}
	res.Total = res.LinesAmount + res.ServiceCharge + res.FeeTotal + res.Rounding
	if !in.TaxInclusive {
		res.Total += res.Tax
	}
	return res
}

func nets(lines []RefundLine) []int64 {
	w := make([]int64, len(lines))
	for i, l := range lines {
		w[i] = l.Net
	}
	return w
}

// qtyShare is the part of a line's rounding share for qty of its total quantity, half rounded away
// from zero so a negative share mirrors a positive one; the whole quantity takes the whole share.
func qtyShare(share, qty, total int64) int64 {
	switch {
	case qty >= total:
		return share
	case qty <= 0:
		return 0
	case share < 0:
		return -RHU(-share, qty, total)
	}
	return RHU(share, qty, total)
}

// AllocateSigned is Allocate for a total that may be negative: the magnitude is allocated and the
// sign put back, so ties still go to the earlier line.
func AllocateSigned(total int64, weights []int64) []int64 {
	if total >= 0 {
		return Allocate(total, weights)
	}
	out := Allocate(-total, weights)
	for i := range out {
		out[i] = -out[i]
	}
	return out
}

// SplitRefund is the default way a refund goes back (CORE-24 rule 3): to the order's payments in
// proportion to their amounts, ties to the earlier payment. The cashier may choose otherwise.
func SplitRefund(total int64, paid []int64) []int64 { return Allocate(total, paid) }

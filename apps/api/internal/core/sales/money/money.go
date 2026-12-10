// Package money computes order totals in integer rupiah.
//
// Rules: docs/architecture/data-model.md section 4.
// Contract: packages/contracts/test-vectors/money (shared with packages/contracts/src/money).
// Every change here needs the same change in TypeScript, and a new vector.
package money

import "sort"

// Discount is either a percentage in basis points or a fixed rupiah amount.
type Discount struct {
	Kind  string `json:"kind"` // "percent" | "amount"
	Value int64  `json:"value"`
}

type LineInput struct {
	UnitPrice      int64     `json:"unit_price"`
	ModifiersTotal int64     `json:"modifiers_total"`
	QtyMilli       int64     `json:"qty_milli"`
	Discount       *Discount `json:"discount"`
	TaxExempt      bool      `json:"tax_exempt"`
	// FeeFlag marks a line whose product carries the fee flag (PAR-16, "kena biaya kemasan"): the fees with FlagOnly
	// apply to flagged lines only.
	FeeFlag bool `json:"fee_flag,omitempty"`
}

// TaxInput is one named tax (PAR-16). Compound: the tax is computed on the taxable base plus every
// tax listed before it, not on the base alone. Compound is ignored when prices include tax.
type TaxInput struct {
	RateBP   int64 `json:"rate_bp"`
	Compound bool  `json:"compound,omitempty"`
}

// FeeInput is one extra fee (PAR-16), already chosen for the order's type by the caller (FeeApplies).
// Kind "percent": Value is basis points of the order base (subtotal less order discount); Kind "amount":
// Value is whole rupiah per order. Taxable: the fee joins the base the taxes are computed on.
type FeeInput struct {
	Kind    string `json:"kind"`
	Value   int64  `json:"value"`
	Taxable bool   `json:"taxable,omitempty"`
	// AfterRounding: the fee is added to the total after rounding and never joins the taxable base (the shipping
	// fee of an online shop order: goods are rounded, the carrier's price is paid as it is). Overrides Taxable.
	AfterRounding bool `json:"after_rounding,omitempty"`
	// FlagOnly (applies_to "product_flag", PAR-16): the fee applies to the lines marked FeeFlag only. A percent fee is
	// computed on the net value of those lines (after both discounts); a fixed fee is charged once when the order has at
	// least one such line. With no flagged line the fee is 0. Every fee without FlagOnly behaves as before.
	FlagOnly bool `json:"flag_only,omitempty"`
}

type OrderInput struct {
	Lines              []LineInput `json:"lines"`
	OrderDiscount      *Discount   `json:"order_discount"`
	ServiceChargeBP    int64       `json:"service_charge_bp"`
	ServiceApplies     bool        `json:"service_applies"`
	TaxIncludesService bool        `json:"tax_includes_service"`
	TaxRateBP          int64       `json:"tax_rate_bp"`
	TaxInclusive       bool        `json:"tax_inclusive"`
	// Taxes, when not empty, replace TaxRateBP: several named taxes on one base (PAR-16). Empty means
	// the single tax of TaxRateBP, computed exactly as before.
	Taxes []TaxInput `json:"taxes,omitempty"`
	// Fees are the extra named fees (packaging, admin), after the service charge and before the taxes.
	Fees         []FeeInput `json:"fees,omitempty"`
	RoundingMode string     `json:"rounding_mode"` // "", "none", "down", "up", "nearest"
	RoundingUnit int64      `json:"rounding_unit"`
	// RoundingAdjust is added to the rounded total (CORE-15: the share of a per-item split's
	// difference that a child carries, see SplitItems). Never takes the total below zero. 0 for
	// every order that is not a child of a split.
	RoundingAdjust int64 `json:"rounding_adjust,omitempty"`
}

type LineResult struct {
	Gross              int64 `json:"gross"`
	LineDiscount       int64 `json:"line_discount"`
	OrderDiscountAlloc int64 `json:"order_discount_alloc"`
	Net                int64 `json:"net"`
}

type OrderResult struct {
	Lines              []LineResult `json:"lines"`
	Subtotal           int64        `json:"subtotal"`
	DiscountTotal      int64        `json:"discount_total"`
	OrderDiscount      int64        `json:"order_discount"`
	ServiceChargeTotal int64        `json:"service_charge_total"`
	TaxTotal           int64        `json:"tax_total"`
	// FeeTotal, FeeLines and TaxLines are set only when the input has Fees or Taxes (PAR-16); FeeLines
	// and TaxLines are the amount of each fee and tax in input order and add up to FeeTotal and TaxTotal.
	FeeTotal int64   `json:"fee_total,omitempty"`
	FeeLines []int64 `json:"fee_lines,omitempty"`
	TaxLines []int64 `json:"tax_lines,omitempty"`
	// TaxBases is the base each tax was computed on, in input order (the taxable value of the order; a compound tax
	// adds the taxes before it). With prices that include tax it is the price without tax, the same for every tax.
	TaxBases []int64 `json:"tax_bases,omitempty"`
	Rounding int64   `json:"rounding"`
	Total    int64   `json:"total"`
}

// RHU rounds a*b/c half up, for non-negative integers.
func RHU(a, b, c int64) int64 { return (a*b + c/2) / c }

// Allocate splits total across weights. Leftover units go to the largest
// remainders; ties go to the earlier index.
func Allocate(total int64, weights []int64) []int64 {
	out := make([]int64, len(weights))
	var sum int64
	for _, w := range weights {
		sum += w
	}
	if sum == 0 || total == 0 {
		return out
	}
	rem := make([]int64, len(weights))
	left := total
	for i, w := range weights {
		out[i] = total * w / sum
		rem[i] = total * w % sum
		left -= out[i]
	}
	idx := make([]int, len(weights))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool { return rem[idx[a]] > rem[idx[b]] })
	for _, i := range idx {
		if left == 0 {
			break
		}
		out[i]++
		left--
	}
	return out
}

func applyDiscount(amount int64, d *Discount) int64 {
	if d == nil {
		return 0
	}
	if d.Kind == "percent" {
		return RHU(amount, d.Value, 10000)
	}
	return min(d.Value, amount)
}

func roundTotal(x int64, mode string, unit int64) int64 {
	if mode == "" || mode == "none" || unit <= 1 {
		return x
	}
	switch mode {
	case "down":
		return x / unit * unit
	case "up":
		return (x + unit - 1) / unit * unit
	default:
		return (x + unit/2) / unit * unit
	}
}

// Compute returns the totals for an order.
func Compute(in OrderInput) OrderResult {
	n := len(in.Lines)
	gross, lineDisc, net := make([]int64, n), make([]int64, n), make([]int64, n)
	var subtotal, lineDiscTotal int64
	for i, ln := range in.Lines {
		gross[i] = RHU(ln.UnitPrice+ln.ModifiersTotal, ln.QtyMilli, 1000)
		lineDisc[i] = applyDiscount(gross[i], ln.Discount)
		net[i] = gross[i] - lineDisc[i]
		subtotal += net[i]
		lineDiscTotal += lineDisc[i]
	}

	orderDisc := applyDiscount(subtotal, in.OrderDiscount)
	alloc := Allocate(orderDisc, net)
	base := subtotal - orderDisc

	var service int64
	if in.ServiceApplies {
		service = RHU(base, in.ServiceChargeBP, 10000)
	}
	var taxable int64
	for i, ln := range in.Lines {
		if !ln.TaxExempt {
			taxable += net[i] - alloc[i]
		}
	}
	if in.TaxIncludesService {
		taxable += service
	}

	var feeLines []int64
	var feeTotal, afterFees int64
	if len(in.Fees) > 0 {
		// The value (after both discounts) of the flagged lines, for the fees that apply to flagged lines only.
		var flaggedBase int64
		flagged := 0
		for i, ln := range in.Lines {
			if ln.FeeFlag {
				flaggedBase += net[i] - alloc[i]
				flagged++
			}
		}
		feeLines = make([]int64, len(in.Fees))
		for i, f := range in.Fees {
			switch {
			case n == 0:
			case f.FlagOnly && flagged == 0:
			case f.FlagOnly && f.Kind == "percent":
				feeLines[i] = RHU(flaggedBase, f.Value, 10000)
			case f.Kind == "percent":
				feeLines[i] = RHU(base, f.Value, 10000)
			default:
				feeLines[i] = f.Value
			}
			feeTotal += feeLines[i]
			if f.AfterRounding {
				afterFees += feeLines[i]
			} else if f.Taxable {
				taxable += feeLines[i]
			}
		}
	}

	taxes := in.Taxes
	if len(taxes) == 0 {
		taxes = []TaxInput{{RateBP: in.TaxRateBP}}
	}
	taxLines := make([]int64, len(taxes))
	taxBases := make([]int64, len(taxes))
	var tax, before int64
	if in.TaxInclusive {
		var rates int64
		weights := make([]int64, len(taxes))
		for i, t := range taxes {
			rates += t.RateBP
			weights[i] = t.RateBP
		}
		tax = taxable - RHU(taxable, 10000, 10000+rates)
		taxLines = Allocate(tax, weights)
		for i := range taxBases {
			taxBases[i] = taxable - tax
		}
		before = base + service + feeTotal - afterFees
	} else {
		for i, t := range taxes {
			b := taxable
			if t.Compound {
				b += tax
			}
			taxBases[i] = b
			taxLines[i] = RHU(b, t.RateBP, 10000)
			tax += taxLines[i]
		}
		before = base + service + feeTotal - afterFees + tax
	}
	rounded := roundTotal(before, in.RoundingMode, in.RoundingUnit)
	if adj := max(in.RoundingAdjust, -rounded); adj != 0 {
		rounded += adj
	}

	res := OrderResult{
		Lines:              make([]LineResult, n),
		Subtotal:           subtotal,
		DiscountTotal:      orderDisc + lineDiscTotal,
		OrderDiscount:      orderDisc,
		ServiceChargeTotal: service,
		TaxTotal:           tax,
		FeeTotal:           feeTotal,
		FeeLines:           feeLines,
		Rounding:           rounded - before,
		Total:              rounded + afterFees,
	}
	if len(in.Taxes) > 0 {
		res.TaxLines, res.TaxBases = taxLines, taxBases
	}
	for i := range in.Lines {
		res.Lines[i] = LineResult{Gross: gross[i], LineDiscount: lineDisc[i], OrderDiscountAlloc: alloc[i], Net: net[i] - alloc[i]}
	}
	return res
}

// ServiceApplies says whether the service charge applies to an order of this type: only when the
// order has a type and the business charges service for it (CORE-13 rule 2). An order without a
// type (order types switched off, a retail shop) is not charged.
func ServiceApplies(orderType string, serviceOrderTypes []string) bool {
	if orderType == "" {
		return false
	}
	for _, t := range serviceOrderTypes {
		if t == orderType {
			return true
		}
	}
	return false
}

// FeeApplies says whether an extra fee applies to an order of this type: a fee with no order types
// applies to every order, typed or not; one with types applies only to a typed order of those types.
func FeeApplies(orderType string, feeOrderTypes []string) bool {
	if len(feeOrderTypes) == 0 {
		return true
	}
	return ServiceApplies(orderType, feeOrderTypes)
}

// DiscountWithinLimit says whether a discount on base stays within a limit in basis points
// (memberships.discount_limit_bp, CORE-12 rule 3). A percentage compares its own rate, so the
// rupiah rounding of rhu never pushes 20% over a 20% limit; a fixed amount (cut to base, as
// Compute does) compares amount/base with the limit exactly, in integers.
func DiscountWithinLimit(d Discount, base, limitBP int64) bool {
	return DiscountBP(d, base) <= limitBP
}

// DiscountBP is the size of a discount in basis points, the unit of the limits: a percentage's own
// value, or a fixed amount (cut to base) as amount/base rounded up, so that DiscountBP <= limit
// exactly when amount*10000 <= base*limit. An approver needs a limit of at least this (CORE-12).
func DiscountBP(d Discount, base int64) int64 {
	if d.Kind == "percent" {
		return d.Value
	}
	base = max(base, 0)
	amount := min(max(d.Value, 0), base)
	if amount == 0 {
		return 0
	}
	return (amount*10000 + base - 1) / base
}

// Tender is one payment as the cashier enters it: Kind "cash" or "other" (every non-cash method:
// QRIS, card, transfer, receivable), and what was handed over or entered.
type Tender struct {
	Kind     string `json:"kind"`
	Tendered int64  `json:"tendered"`
}

// PaymentResult is one tender as it is recorded: the amount applied to the order and the change.
type PaymentResult struct {
	Amount    int64 `json:"amount"`
	ChangeDue int64 `json:"change_due"`
}

// Settlement is the result of paying an order with one or more tenders (CORE-19).
type Settlement struct {
	Payments    []PaymentResult `json:"payments"`
	Paid        int64           `json:"paid"`         // sum of the amounts
	Remaining   int64           `json:"remaining"`    // still to pay, never negative
	Excess      int64           `json:"excess"`       // paid over the total; only a non-cash tender can cause it
	ChangeTotal int64           `json:"change_total"` // change handed back, from cash tenders only
}

// Settle applies tenders to total in the order given. Cash covers at most what is still due and the
// rest is change; a non-cash tender is taken as entered, so entering more than is due shows as
// Excess (CORE-19 rule 2: only cash may exceed the total, as change).
func Settle(total int64, tenders []Tender) Settlement {
	s := Settlement{Payments: make([]PaymentResult, len(tenders))}
	for i, t := range tenders {
		due := max(total-s.Paid, 0)
		p := PaymentResult{Amount: t.Tendered}
		if t.Kind == "cash" {
			p.Amount = min(t.Tendered, due)
			p.ChangeDue = t.Tendered - p.Amount
		}
		s.Payments[i] = p
		s.Paid += p.Amount
		s.ChangeTotal += p.ChangeDue
	}
	s.Remaining = max(total-s.Paid, 0)
	s.Excess = max(s.Paid-total, 0)
	return s
}

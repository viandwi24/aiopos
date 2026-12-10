package money

// Split bill (CORE-15, docs/architecture/data-model.md section 4.6). Mirrored by
// packages/contracts/src/money/split.ts; vectors with "split_equal" or "split_items" test both.

// SplitEqual divides total into n parts: every part is total/n rounded down to whole rupiah and the
// remainder goes to the last part (CORE-15 rule 4), so the parts always add up to total. n < 1
// returns nil.
func SplitEqual(total int64, n int) []int64 {
	if n < 1 {
		return nil
	}
	total = max(total, 0)
	out := make([]int64, n)
	each := total / int64(n)
	for i := range out {
		out[i] = each
	}
	out[n-1] += total - each*int64(n)
	return out
}

// SplitLine is how much of one line of the parent (by index) goes into a part.
type SplitLine struct {
	Line     int   `json:"line"`
	QtyMilli int64 `json:"qty_milli"`
}

// SplitPart is one child order of a per-item split.
type SplitPart struct {
	Lines []SplitLine `json:"lines"`
}

// Codes of CheckSplit. A per-item split that fails one of them is refused.
const (
	SplitTooFewParts  = "too_few_parts"    // fewer than two parts
	SplitEmptyPart    = "empty_part"       // a part without lines
	SplitBadLine      = "bad_line"         // a line index outside the parent, or a quantity <= 0
	SplitNotAssigned  = "not_all_assigned" // the parts do not take exactly every line's quantity
	SplitFraction     = "fraction"         // a line cut into pieces that are not whole units
	SplitHasDiscounts = "has_discounts"    // the parent carries discounts: give them when paying a part
)

// CheckSplit says whether parts are a valid per-item split of parent, or why not (a Split* code).
// Every line of the parent goes entirely into the parts; a line may be cut only into whole units
// (2 coffees into 1 + 1), a weighed quantity (1.250 kg) moves whole. Discounts are given when a part
// is paid, so the parent may not carry any.
func CheckSplit(parent OrderInput, parts []SplitPart) string {
	if len(parts) < 2 {
		return SplitTooFewParts
	}
	if parent.OrderDiscount != nil {
		return SplitHasDiscounts
	}
	for _, ln := range parent.Lines {
		if ln.Discount != nil {
			return SplitHasDiscounts
		}
	}
	taken := make([]int64, len(parent.Lines))
	for _, p := range parts {
		if len(p.Lines) == 0 {
			return SplitEmptyPart
		}
		for _, sl := range p.Lines {
			if sl.Line < 0 || sl.Line >= len(parent.Lines) || sl.QtyMilli <= 0 {
				return SplitBadLine
			}
			whole := parent.Lines[sl.Line].QtyMilli
			if sl.QtyMilli != whole && (sl.QtyMilli%1000 != 0 || whole%1000 != 0) {
				return SplitFraction
			}
			taken[sl.Line] += sl.QtyMilli
		}
	}
	for i, ln := range parent.Lines {
		if taken[i] != ln.QtyMilli {
			return SplitNotAssigned
		}
	}
	return ""
}

// SplitItems computes the children of a valid per-item split (CheckSplit == ""). Each child is an
// order of its own, with the parent's rates and its share of the lines, computed by Compute. Because
// service, tax and rounding are rounded per child, the children may add up to more or less than the
// parent. That difference is spread over the children as RoundingAdjust with Allocate, weighted by
// each child's own total (largest remainder, ties to the earlier child; equal weights when every
// child is zero). A share never exceeds the child's total, so no child goes below zero and the
// children always add up to the parent's total exactly (CORE-15 criterion 1, ADR 0022).
func SplitItems(parent OrderInput, parts []SplitPart) ([]OrderInput, []OrderResult) {
	want := Compute(parent).Total
	ins := make([]OrderInput, len(parts))
	outs := make([]OrderResult, len(parts))
	weights := make([]int64, len(parts))
	var sum int64
	for i, p := range parts {
		in := parent
		in.OrderDiscount, in.RoundingAdjust = nil, 0
		in.Lines = make([]LineInput, len(p.Lines))
		for j, sl := range p.Lines {
			ln := parent.Lines[sl.Line]
			ln.QtyMilli, ln.Discount = sl.QtyMilli, nil
			in.Lines[j] = ln
		}
		ins[i], outs[i] = in, Compute(in)
		weights[i] = outs[i].Total
		sum += outs[i].Total
	}
	diff := want - sum
	if diff == 0 || len(parts) == 0 {
		return ins, outs
	}
	if sum == 0 {
		for i := range weights {
			weights[i] = 1
		}
	}
	sign := int64(1)
	if diff < 0 {
		sign, diff = -1, -diff
	}
	for i, share := range Allocate(diff, weights) {
		if share == 0 {
			continue
		}
		ins[i].RoundingAdjust = sign * share
		outs[i] = Compute(ins[i])
	}
	return ins, outs
}

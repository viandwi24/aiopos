package money

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// refundVector is the optional "refunds" part of a money vector (V11 on): refunds made one after
// another on the order of the vector, each with its expected result.
type refundVector struct {
	ID      string     `json:"id"`
	Input   OrderInput `json:"input"`
	Refunds []struct {
		Lines []struct {
			Line     int   `json:"line"`
			QtyMilli int64 `json:"qty_milli"`
		} `json:"lines"`
		Expected RefundResult `json:"expected"`
		Split    *struct {
			Paid     []int64 `json:"paid"`
			Expected []int64 `json:"expected"`
		} `json:"split"`
	} `json:"refunds"`
}

func TestRefundVectors(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(vectorDir, "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var v refundVector
		if err := json.Unmarshal(raw, &v); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		if len(v.Refunds) == 0 {
			continue
		}
		seen++
		t.Run(v.ID, func(t *testing.T) {
			order := Compute(v.Input)
			in := RefundInput{Lines: make([]RefundLine, len(order.Lines)), ServiceCharge: order.ServiceChargeTotal,
				Tax: order.TaxTotal, Rounding: order.Rounding, TaxInclusive: v.Input.TaxInclusive,
				FeeAmounts: order.FeeLines, TaxAmounts: order.TaxLines,
				RefundedFeeAmounts: make([]int64, len(order.FeeLines)), RefundedTaxAmounts: make([]int64, len(order.TaxLines))}
			for _, f := range v.Input.Fees {
				in.FeeFlagOnly = append(in.FeeFlagOnly, f.FlagOnly)
			}
			for i, l := range order.Lines {
				in.Lines[i] = RefundLine{Net: l.Net, QtyMilli: v.Input.Lines[i].QtyMilli, TaxExempt: v.Input.Lines[i].TaxExempt, FeeFlag: v.Input.Lines[i].FeeFlag}
			}
			var sum int64
			for k, step := range v.Refunds {
				for i := range in.Lines {
					in.Lines[i].QtyMilliNow = 0
				}
				for _, l := range step.Lines {
					in.Lines[l.Line].QtyMilliNow += l.QtyMilli
				}
				got := Refund(in)
				if !reflect.DeepEqual(got, step.Expected) {
					t.Fatalf("refund %d: got %+v\nwant %+v", k+1, got, step.Expected)
				}
				if sp := step.Split; sp != nil {
					if s := SplitRefund(got.Total, sp.Paid); !reflect.DeepEqual(s, sp.Expected) {
						t.Errorf("refund %d split: got %v want %v", k+1, s, sp.Expected)
					}
				}
				for i := range in.Lines {
					in.Lines[i].RefundedQtyMilli += in.Lines[i].QtyMilliNow
					in.Lines[i].RefundedAmount += got.Lines[i].Amount
				}
				in.RefundedService += got.ServiceCharge
				in.RefundedTax += got.Tax
				for i, p := range got.FeeParts {
					in.RefundedFeeAmounts[i] += p
				}
				for i, p := range got.TaxParts {
					in.RefundedTaxAmounts[i] += p
				}
				// Every per-fee and per-tax part adds up to the figure it splits (PAR-16).
				if sumOf(got.TaxParts) != got.Tax && len(got.TaxParts) > 0 {
					t.Errorf("refund %d: tax parts %v do not add up to %d", k+1, got.TaxParts, got.Tax)
				}
				if len(got.FeeParts) > 0 && sumOf(got.FeeParts) != got.FeeTotal {
					t.Errorf("refund %d: fee parts %v do not add up to %d", k+1, got.FeeParts, got.FeeTotal)
				}
				sum += got.Total
				if sum > order.Total || got.Total <= 0 {
					t.Errorf("refund %d gave back %d, %d in all of %d paid", k+1, got.Total, sum, order.Total)
				}
			}
			if last := v.Refunds[len(v.Refunds)-1].Expected; last.Full && sum != order.Total {
				t.Errorf("full refund gave back %d, the order was %d", sum, order.Total)
			}
		})
	}
	if seen < 2 {
		t.Fatalf("expected at least 2 vectors with refunds, got %d", seen)
	}
}

func TestRefundNothingNowGivesNothing(t *testing.T) {
	got := Refund(RefundInput{Lines: []RefundLine{{Net: 1000, QtyMilli: 1000}}, ServiceCharge: 50, Tax: 110})
	if got.Total != 0 || got.Full {
		t.Fatalf("got %+v", got)
	}
}

func sumOf(v []int64) (s int64) {
	for _, x := range v {
		s += x
	}
	return s
}

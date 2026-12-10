package money

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// splitVector is the optional split part of a money vector (V13 on): a per-item split of the
// vector's order with each child's expected result, equal splits, and validity checks.
type splitVector struct {
	ID         string     `json:"id"`
	Input      OrderInput `json:"input"`
	SplitItems *struct {
		Parts    []SplitPart `json:"parts"`
		Children []struct {
			RoundingAdjust int64       `json:"rounding_adjust"`
			Expected       OrderResult `json:"expected"`
		} `json:"children"`
	} `json:"split_items"`
	SplitEqual []struct {
		Total int64   `json:"total"`
		N     int     `json:"n"`
		Parts []int64 `json:"parts"`
	} `json:"split_equal"`
	SplitChecks []struct {
		Parts []SplitPart `json:"parts"`
		Code  string      `json:"code"`
	} `json:"split_checks"`
}

func TestSplitVectors(t *testing.T) {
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
		var v splitVector
		if err := json.Unmarshal(raw, &v); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		if v.SplitItems == nil && v.SplitEqual == nil && v.SplitChecks == nil {
			continue
		}
		seen++
		t.Run(v.ID, func(t *testing.T) {
			if s := v.SplitItems; s != nil {
				if code := CheckSplit(v.Input, s.Parts); code != "" {
					t.Fatalf("split refused: %s", code)
				}
				ins, outs := SplitItems(v.Input, s.Parts)
				if len(outs) != len(s.Children) {
					t.Fatalf("%d children, want %d", len(outs), len(s.Children))
				}
				var sum int64
				for i, c := range s.Children {
					if ins[i].RoundingAdjust != c.RoundingAdjust {
						t.Errorf("child %d adjust %d want %d", i, ins[i].RoundingAdjust, c.RoundingAdjust)
					}
					if !reflect.DeepEqual(outs[i], c.Expected) {
						t.Errorf("child %d got %+v\nwant %+v", i, outs[i], c.Expected)
					}
					// A child paid later is recomputed from its own input: same result.
					if again := Compute(ins[i]); !reflect.DeepEqual(again, outs[i]) {
						t.Errorf("child %d recomputed %+v", i, again)
					}
					sum += outs[i].Total
				}
				if want := Compute(v.Input).Total; sum != want {
					t.Errorf("children add up to %d, parent %d", sum, want)
				}
			}
			for _, e := range v.SplitEqual {
				if got := SplitEqual(e.Total, e.N); !reflect.DeepEqual(got, e.Parts) {
					t.Errorf("SplitEqual(%d, %d) = %v want %v", e.Total, e.N, got, e.Parts)
				}
			}
			for i, c := range v.SplitChecks {
				if got := CheckSplit(v.Input, c.Parts); got != c.Code {
					t.Errorf("check %d: %q want %q", i, got, c.Code)
				}
			}
		})
	}
	if seen < 2 {
		t.Fatalf("expected at least 2 split vectors, found %d", seen)
	}
}

func TestSplitEqualAlwaysAddsUp(t *testing.T) {
	for total := int64(0); total < 500; total += 7 {
		for n := 1; n <= 12; n++ {
			var sum int64
			parts := SplitEqual(total, n)
			for i, p := range parts {
				if i < n-1 && p != total/int64(n) {
					t.Fatalf("part %d of %d/%d is %d", i, total, n, p)
				}
				sum += p
			}
			if sum != total {
				t.Fatalf("%d/%d adds up to %d", total, n, sum)
			}
		}
	}
	if SplitEqual(100, 0) != nil {
		t.Fatal("n < 1 is no split")
	}
}

func TestRoundingAdjustNeverBelowZero(t *testing.T) {
	r := Compute(OrderInput{Lines: []LineInput{{UnitPrice: 500, QtyMilli: 1000}}, RoundingAdjust: -900})
	if r.Total != 0 || r.Rounding != -500 {
		t.Fatalf("%+v", r)
	}
}

// ADR 0022: whatever the rounding, the children add up to the parent and none goes below zero.
func TestSplitItemsAlwaysAddsUp(t *testing.T) {
	prices := []int64{100, 300, 400, 950, 1250, 18000, 22500}
	for _, mode := range []string{"none", "down", "up", "nearest"} {
		for _, unit := range []int64{100, 500, 1000} {
			for n := 2; n <= 6; n++ {
				for start := range prices {
					in := OrderInput{RoundingMode: mode, RoundingUnit: unit, TaxRateBP: 1100, ServiceApplies: true, ServiceChargeBP: 500}
					parts := make([]SplitPart, n)
					for i := range n {
						in.Lines = append(in.Lines, LineInput{UnitPrice: prices[(start+i)%len(prices)], QtyMilli: 1000})
						parts[i] = SplitPart{Lines: []SplitLine{{Line: i, QtyMilli: 1000}}}
					}
					_, outs := SplitItems(in, parts)
					var sum int64
					for _, o := range outs {
						if o.Total < 0 {
							t.Fatalf("%s/%d n=%d: negative child %+v", mode, unit, n, o)
						}
						sum += o.Total
					}
					if want := Compute(in).Total; sum != want {
						t.Fatalf("%s/%d n=%d start=%d: children %d parent %d", mode, unit, n, start, sum, want)
					}
				}
			}
		}
	}
}

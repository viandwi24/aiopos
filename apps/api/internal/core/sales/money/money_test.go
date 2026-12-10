package money

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

const vectorDir = "../../../../../../packages/contracts/test-vectors/money"

type vector struct {
	ID       string      `json:"id"`
	Input    OrderInput  `json:"input"`
	Expected OrderResult `json:"expected"`
	// Optional parts (V8 on): paying the order's total, and discount limit checks.
	Settlement *struct {
		Tenders  []Tender   `json:"tenders"`
		Expected Settlement `json:"expected"`
	} `json:"settlement"`
	DiscountChecks []struct {
		Discount Discount `json:"discount"`
		Base     int64    `json:"base"`
		LimitBP  int64    `json:"limit_bp"`
		BP       int64    `json:"bp"`
		Within   bool     `json:"within"`
	} `json:"discount_checks"`
}

func TestVectors(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(vectorDir, "*.json"))
	if err != nil || len(files) < 5 {
		t.Fatalf("expected at least 5 vectors in %s, got %d (%v)", vectorDir, len(files), err)
	}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var v vector
		if err := json.Unmarshal(raw, &v); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		t.Run(v.ID, func(t *testing.T) {
			got := Compute(v.Input)
			if !reflect.DeepEqual(got, v.Expected) {
				t.Errorf("got %+v\nwant %+v", got, v.Expected)
			}
			if st := v.Settlement; st != nil {
				if s := Settle(got.Total, st.Tenders); !reflect.DeepEqual(s, st.Expected) {
					t.Errorf("settlement got %+v\nwant %+v", s, st.Expected)
				}
			}
			for i, c := range v.DiscountChecks {
				if w := DiscountWithinLimit(c.Discount, c.Base, c.LimitBP); w != c.Within {
					t.Errorf("discount check %d: got %v want %v", i, w, c.Within)
				}
				if bp := DiscountBP(c.Discount, c.Base); bp != c.BP {
					t.Errorf("discount check %d: bp %d want %d", i, bp, c.BP)
				}
			}
		})
	}
}

func TestAllocateTiesGoToEarlierLine(t *testing.T) {
	got := Allocate(100, []int64{1000, 1000, 1000})
	if !reflect.DeepEqual(got, []int64{34, 33, 33}) {
		t.Fatalf("got %v", got)
	}
}

func TestServiceApplies(t *testing.T) {
	types := []string{"dine_in"}
	if !ServiceApplies("dine_in", types) || ServiceApplies("takeaway", types) || ServiceApplies("", types) || ServiceApplies("dine_in", nil) {
		t.Fatal("service applies only to a typed order of a charged type")
	}
}

func TestSettleCashOnlyIsChange(t *testing.T) {
	s := Settle(47500, []Tender{{Kind: "cash", Tendered: 100000}})
	if s.Payments[0] != (PaymentResult{Amount: 47500, ChangeDue: 52500}) || s.Remaining != 0 || s.Excess != 0 {
		t.Fatalf("%+v", s)
	}
	short := Settle(47500, []Tender{{Kind: "other", Tendered: 20000}})
	if short.Remaining != 27500 || short.Paid != 20000 {
		t.Fatalf("%+v", short)
	}
	over := Settle(47500, []Tender{{Kind: "other", Tendered: 50000}})
	if over.Excess != 2500 || over.ChangeTotal != 0 {
		t.Fatalf("%+v", over)
	}
}

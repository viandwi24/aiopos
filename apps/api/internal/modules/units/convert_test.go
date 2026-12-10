package units

import (
	"encoding/json"
	"os"
	"testing"
)

// The same vectors the TypeScript twin passes (packages/contracts/test-vectors/stock-units/convert.json).
const vectorFile = "../../../../../packages/contracts/test-vectors/stock-units/convert.json"

type convCase struct {
	Name        string `json:"name"`
	QtyMilli    int64  `json:"qty_milli"`
	FactorMilli int64  `json:"factor_milli"`
	Expected    int64  `json:"expected"`
}

type tierCase struct {
	Name      string `json:"name"`
	UnitPrice int64  `json:"unit_price"`
	Tiers     []struct {
		MinQtyMilli int64 `json:"min_qty_milli"`
		Price       int64 `json:"price"`
	} `json:"tiers"`
	QtyMilli int64 `json:"qty_milli"`
	Expected int64 `json:"expected"`
}

func TestConvertVectors(t *testing.T) {
	raw, err := os.ReadFile(vectorFile)
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		BaseQty   []convCase `json:"base_qty"`
		Extra     []convCase `json:"extra"`
		TierPrice []tierCase `json:"tier_price"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	for _, c := range v.BaseQty {
		if got := BaseQtyMilli(c.QtyMilli, c.FactorMilli); got != c.Expected {
			t.Errorf("%s: base qty %d, want %d", c.Name, got, c.Expected)
		}
	}
	for _, c := range v.Extra {
		if got := ExtraStockMilli(c.QtyMilli, c.FactorMilli); got != c.Expected {
			t.Errorf("%s: extra %d, want %d", c.Name, got, c.Expected)
		}
	}
	for _, c := range v.TierPrice {
		tiers := make([]Tier, 0, len(c.Tiers))
		for _, x := range c.Tiers {
			tiers = append(tiers, Tier{MinQtyMilli: x.MinQtyMilli, Price: x.Price})
		}
		if got := TierPrice(c.UnitPrice, tiers, c.QtyMilli); got != c.Expected {
			t.Errorf("%s: price %d, want %d", c.Name, got, c.Expected)
		}
	}
}

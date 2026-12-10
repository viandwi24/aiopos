package loyalty

import "testing"

func TestEarnPointsWithRules(t *testing.T) {
	r := DefaultRules // Rp10.000 = 1 poin
	coffee := EarnLine{ProductID: "p-kopi", CategoryID: "c-kopi", QtyMilli: 2000, Net: 30000, Tax: 3300}
	tea := EarnLine{ProductID: "p-teh", CategoryID: "c-minum", QtyMilli: 1000, Net: 20000, Tax: 2200}
	lines := []EarnLine{coffee, tea}
	cat := PointRule{Scope: ruleCategory, TargetID: "c-kopi", Mode: rulePerUnit, Points: 2}
	teaAmount := PointRule{Scope: ruleProduct, TargetID: "p-teh", Mode: rulePerAmount, Points: 1, Amount: 5000}

	cases := []struct {
		name  string
		total int64
		lines []EarnLine
		rules []PointRule
		mult  int64
		want  int64
	}{
		{"no rules is the old behaviour", 55500, lines, nil, BP, 5},
		{"rules that match nothing keep the old behaviour", 55500, lines, []PointRule{{Scope: ruleCategory, TargetID: "c-lain", Mode: rulePerUnit, Points: 9}}, BP, 5},
		{"category rule: 2 points per cup, the rest per rupiah", 55500, lines, []PointRule{cat}, BP, 4 + (55500-33300)/10000},
		{"per amount rule on a product", 55500, lines, []PointRule{teaAmount}, BP, 4 + (55500-22200)/10000},
		{"both rules leave only the unmatched remainder", 55500, lines, []PointRule{cat, teaAmount}, BP, 4 + 4},
		{"a product rule beats a category rule", 55500, []EarnLine{{ProductID: "p-teh", CategoryID: "c-kopi", QtyMilli: 1000, Net: 20000}}, []PointRule{cat, {Scope: ruleProduct, TargetID: "p-teh", Mode: rulePerUnit, Points: 7}}, BP, 7 + (55500-20000)/10000},
		{"quantity in thousandths is floored", 20000, []EarnLine{{ProductID: "p", QtyMilli: 1500, Net: 20000}}, []PointRule{{Scope: ruleProduct, TargetID: "p", Mode: rulePerUnit, Points: 3}}, BP, 4},
		{"the tier multiplier applies to rule points too", 55500, lines, []PointRule{cat, teaAmount}, 12500, 10},
		{"a reward line earns nothing and leaves the base", 33300, []EarnLine{coffee, {ProductID: "p-teh", QtyMilli: 1000, Net: 0, Reward: true}}, []PointRule{{Scope: ruleProduct, TargetID: "p-teh", Mode: rulePerUnit, Points: 5}}, BP, 33300 / 10000},
		{"a total of zero earns nothing", 0, lines, []PointRule{cat}, BP, 0},
		{"the matched share never makes the base negative", 1000, lines, []PointRule{cat}, BP, 4},
	}
	for _, c := range cases {
		if got := EarnPointsWithRules(c.total, c.lines, c.rules, r, c.mult); got != c.want {
			t.Errorf("%s: %d points, want %d", c.name, got, c.want)
		}
	}
}

func TestEarnPointsWithRulesNeverOverflows(t *testing.T) {
	huge := []EarnLine{{ProductID: "p", QtyMilli: 9_000_000_000_000, Net: 1_000_000_000_000}}
	rules := []PointRule{{Scope: ruleProduct, TargetID: "p", Mode: rulePerUnit, Points: 1_000_000}}
	if got := EarnPointsWithRules(1_000_000_000_000, huge, rules, DefaultRules, 100_000); got != MaxPoints {
		t.Fatalf("%d, want the cap %d", got, MaxPoints)
	}
}

package commission

import (
	"testing"

	"github.com/google/uuid"
)

func TestCommissionRoundsHalfUp(t *testing.T) {
	for _, c := range []struct {
		name string
		base int64
		bp   int32
		want int64
	}{
		{"exact", 100_000, 500, 5_000},
		{"half goes up", 10, 500, 1},            // 0.5 -> 1
		{"below half goes down", 9, 500, 0},     // 0.45 -> 0
		{"above half", 11, 500, 1},              // 0.55 -> 1
		{"1.5 -> 2", 30, 500, 2},                // 1.5 -> 2
		{"2.5 -> 3 (not banker's)", 50, 500, 3}, // 2.5 -> 3
		{"fraction percent", 12_345, 250, 309},  // 308.625 -> 309
		{"full rate", 12_345, 10_000, 12_345},
		{"zero rate", 12_345, 0, 0},
		{"zero base", 0, 500, 0},
		{"negative base earns nothing", -100, 500, 0},
		{"huge base does not overflow", 900_000_000_000_000_000, 10_000, 900_000_000_000_000_000},
	} {
		if got := Commission(c.base, c.bp); got != c.want {
			t.Errorf("%s: Commission(%d, %d) = %d, want %d", c.name, c.base, c.bp, got, c.want)
		}
	}
}

func TestResolvePrecedence(t *testing.T) {
	prod, cat, otherCat := uuid.New(), uuid.New(), uuid.New()
	r := Rates{Default: 100, Rules: map[RuleKey]int32{
		{"all", uuid.Nil}: 200,
		{"category", cat}: 300,
		{"product", prod}: 0, // switched off on purpose
	}}
	nc := func(id uuid.UUID) uuid.NullUUID { return uuid.NullUUID{UUID: id, Valid: true} }
	for _, c := range []struct {
		name string
		p    uuid.UUID
		c    uuid.NullUUID
		want int32
	}{
		{"product rule wins even at 0", prod, nc(cat), 0},
		{"category beats all", uuid.New(), nc(cat), 300},
		{"all beats default", uuid.New(), nc(otherCat), 200},
		{"no category falls to all", uuid.New(), uuid.NullUUID{}, 200},
	} {
		if got := r.Resolve(c.p, c.c); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
	if got := (Rates{Default: 100}).Resolve(uuid.New(), uuid.NullUUID{}); got != 100 {
		t.Errorf("default: %d", got)
	}
}

func TestLineBases(t *testing.T) {
	ids := []uuid.UUID{uuid.MustParse("00000000-0000-7000-8000-000000000001"), uuid.MustParse("00000000-0000-7000-8000-000000000002"), uuid.MustParse("00000000-0000-7000-8000-000000000003")}
	lines := []LineIn{{ids[0], 50_000, false}, {ids[1], 30_000, false}, {ids[2], 20_000, true}}
	sum := func(v []int64) (s int64) {
		for _, x := range v {
			s += x
		}
		return
	}

	// Tax outside the price: the base is the net value.
	if got := LineBases(lines, false, 11_000); got[0] != 50_000 || got[1] != 30_000 || got[2] != 20_000 {
		t.Errorf("not inclusive: %v", got)
	}
	// Inclusive: tax_total 8000 over the two taxable lines (50000, 30000); the exempt line takes none.
	got := LineBases(lines, true, 8_000)
	if got[0] != 50_000-5_000 || got[1] != 30_000-3_000 || got[2] != 20_000 {
		t.Errorf("inclusive: %v", got)
	}
	if sum(got) != 100_000-8_000 {
		t.Errorf("shares must add up to the tax: %d", sum(got))
	}
	// Cumulative split keeps the sum exact when the shares do not divide: 100 over 3 equal lines.
	three := []LineIn{{ids[0], 100, false}, {ids[1], 100, false}, {ids[2], 100, false}}
	got = LineBases(three, true, 100)
	if sum(got) != 300-100 {
		t.Errorf("remainder lost: %v", got)
	}
	// Every line exempt: the tax is split over all of them anyway (report rule).
	ex := []LineIn{{ids[0], 100, true}, {ids[1], 100, true}}
	if got := LineBases(ex, true, 20); sum(got) != 200-20 {
		t.Errorf("all exempt: %v", got)
	}
	// No weight at all: the first line takes the tax.
	zero := []LineIn{{ids[0], 0, false}, {ids[1], 0, false}}
	if got := LineBases(zero, true, 7); got[0] != -7 || got[1] != 0 {
		t.Errorf("zero weights: %v", got)
	}
}

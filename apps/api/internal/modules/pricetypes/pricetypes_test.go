package pricetypes

import (
	"testing"

	"github.com/google/uuid"
)

func TestCheckLines(t *testing.T) {
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	prices := map[uuid.UUID]int64{a: 12000, b: 5000}
	lines := []OrderLine{
		{ID: uuid.New(), VariantID: a, UnitPrice: 12000, Active: true, BaseUnit: true},  // matches
		{ID: uuid.New(), VariantID: b, UnitPrice: 5500, Active: true, BaseUnit: true},   // differs
		{ID: uuid.New(), VariantID: c, UnitPrice: 999, Active: true, BaseUnit: true},    // no typed price: not checked
		{ID: uuid.New(), VariantID: b, UnitPrice: 1, Active: false, BaseUnit: true},     // voided: not checked
		{ID: uuid.New(), VariantID: b, UnitPrice: 60000, Active: true, BaseUnit: false}, // another unit: not checked (v1)
	}
	got := CheckLines(lines, prices)
	if len(got) != 1 || got[0].VariantID != b || got[0].Expected != 5000 || got[0].Actual != 5500 {
		t.Fatalf("mismatches: %+v", got)
	}
	if len(CheckLines(nil, prices)) != 0 {
		t.Fatal("no lines, no mismatches")
	}
}

func TestBaseUnit(t *testing.T) {
	for ext, want := range map[string]bool{
		``: true, `{}`: true, `not json`: true,
		`{"retail.units":{"unit_factor":1}}`: true, `{"retail.units":{"unit_factor":12}}`: false,
		`{"retail.units":{"unit_factor":0.5}}`: false, `{"fnb.tables":{}}`: true,
	} {
		if got := baseUnit([]byte(ext)); got != want {
			t.Errorf("baseUnit(%q) = %v, want %v", ext, got, want)
		}
	}
}

func TestNormalisePhone(t *testing.T) {
	for in, want := range map[string]string{
		"0812 3456 789": "0812345678" + "9", "+62 812-3456-789": "08123456789", "62812345678": "0812345678", "812345678": "0812345678",
	} {
		if got, ok := normalisePhone(in); !ok || got != want {
			t.Errorf("normalisePhone(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	for _, bad := range []string{"", "abc", "123", "0812x345678"} {
		if _, ok := normalisePhone(bad); ok {
			t.Errorf("normalisePhone(%q) accepted", bad)
		}
	}
}

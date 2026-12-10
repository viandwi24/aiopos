package platform

import (
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"pos/api/internal/core/platform/api"
)

// Extra taxes and fees (PAR-16) live in business_settings as two small JSON lists. This file reads, normalises
// and checks them. The owner enters every rate; nothing is ever pre-filled (hard rule 8).

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		return []byte("[]")
	}
	return b
}

func decodeTaxes(raw []byte) []api.TaxRate {
	out := []api.TaxRate{}
	_ = json.Unmarshal(raw, &out)
	return out
}

func decodeFees(raw []byte) []api.ExtraFee {
	out := []api.ExtraFee{}
	_ = json.Unmarshal(raw, &out)
	for i := range out {
		if out[i].OrderTypes == nil {
			out[i].OrderTypes = []string{}
		}
		if out[i].AppliesTo == api.FeeAppliesAll {
			out[i].AppliesTo = "" // "all" is the default and is not stored
		}
	}
	return out
}

// withTaxIDs trims names and gives a new entry (no id) an id, so the cashier and reports can tell entries apart.
func withTaxIDs(in []api.TaxRate) []api.TaxRate {
	out := make([]api.TaxRate, len(in))
	for i, t := range in {
		t.Name = strings.TrimSpace(t.Name)
		if t.ID == uuid.Nil {
			t.ID = newID()
		}
		out[i] = t
	}
	return out
}

func withFeeIDs(in []api.ExtraFee) []api.ExtraFee {
	out := make([]api.ExtraFee, len(in))
	for i, f := range in {
		f.Name = strings.TrimSpace(f.Name)
		if f.ID == uuid.Nil {
			f.ID = newID()
		}
		if f.OrderTypes == nil {
			f.OrderTypes = []string{}
		}
		if f.AppliesTo == api.FeeAppliesAll {
			f.AppliesTo = ""
		}
		out[i] = f
	}
	return out
}

func newID() uuid.UUID {
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.New()
	}
	return id
}

// validateCharges checks the tax name and both lists. A compound tax needs prices without tax inside: with tax
// inside the price there is no base to add an earlier tax to.
func validateCharges(s api.BusinessSettings, fail func(field, code, msg string)) {
	if n := utf8.RuneCountInString(strings.TrimSpace(s.TaxName)); n < 1 || n > 40 {
		fail("tax_name", "invalid", "Nama pajak 1 sampai 40 karakter.")
	}
	if len(s.ExtraTaxes) > api.MaxExtraTaxes {
		fail("extra_taxes", "too_many", "Pajak tambahan paling banyak 5.")
	}
	for _, t := range s.ExtraTaxes {
		if n := utf8.RuneCountInString(t.Name); n < 1 || n > 40 {
			fail("extra_taxes", "invalid", "Nama pajak 1 sampai 40 karakter.")
			break
		}
		if t.RateBP < 0 || t.RateBP > 10000 {
			fail("extra_taxes", "out_of_range", "Tarif pajak 0 sampai 10000 (basis point, 1000 = 10%).")
			break
		}
	}
	if s.TaxInclusive {
		for _, t := range s.ExtraTaxes {
			if t.Compound {
				fail("extra_taxes", "compound_inclusive", "Pajak majemuk hanya untuk harga yang belum termasuk pajak.")
				break
			}
		}
	}
	if len(s.Fees) > api.MaxExtraFees {
		fail("fees", "too_many", "Biaya tambahan paling banyak 10.")
	}
	for _, f := range s.Fees {
		if n := utf8.RuneCountInString(f.Name); n < 1 || n > 40 {
			fail("fees", "invalid", "Nama biaya 1 sampai 40 karakter.")
			break
		}
		switch f.Kind {
		case "percent":
			if f.Value < 0 || f.Value > 10000 {
				fail("fees", "out_of_range", "Biaya persen 0 sampai 10000 (basis point, 200 = 2%).")
			}
		case "amount":
			if f.Value < 0 || f.Value > 1_000_000_000 {
				fail("fees", "out_of_range", "Biaya tetap 0 sampai Rp1.000.000.000.")
			}
		default:
			fail("fees", "invalid", "Jenis biaya harus percent atau amount.")
		}
		if f.AppliesTo != "" && f.AppliesTo != api.FeeAppliesAll && f.AppliesTo != api.FeeAppliesProductFlag {
			fail("fees", "invalid", "Berlaku untuk harus all atau product_flag.")
		}
		for _, t := range f.OrderTypes {
			if t != "dine_in" && t != "takeaway" && t != "delivery" {
				fail("fees", "invalid", "Jenis pesanan biaya harus dine_in, takeaway, atau delivery.")
				break
			}
		}
	}
}

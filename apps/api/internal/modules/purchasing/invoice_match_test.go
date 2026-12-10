package purchasing

import (
	"testing"

	"github.com/google/uuid"
)

func TestSuggest(t *testing.T) {
	cands := []candidate{
		newCandidate(uuid.MustParse("00000000-0000-0000-0000-000000000001"), "Gula pasir 1 kg"),
		newCandidate(uuid.MustParse("00000000-0000-0000-0000-000000000002"), "Kopi bubuk - 250 g"),
		newCandidate(uuid.MustParse("00000000-0000-0000-0000-000000000003"), "Kopi"),
	}
	tests := []struct {
		name   string
		want   string
		wantOK bool
	}{
		{"GULA  PASIR 1 KG.", "Gula pasir 1 kg", true},
		{"kopi bubuk 250 g ", "Kopi bubuk - 250 g", true},
		{"Kopi bubuk premium 250 g", "Kopi bubuk - 250 g", true}, // contains the candidate; the longest wins over "Kopi"
		{"Biaya kirim", "", false},
		{"", "", false},
		{"ab", "", false},
	}
	for _, tc := range tests {
		got, ok := suggest(tc.name, cands)
		if ok != tc.wantOK || (ok && got.Name != tc.want) {
			t.Errorf("suggest(%q) = %q, %v; want %q, %v", tc.name, got.Name, ok, tc.want, tc.wantOK)
		}
	}
}

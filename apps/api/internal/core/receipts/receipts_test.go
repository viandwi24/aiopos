package receipts

import (
	"strings"
	"testing"

	"pos/api/internal/core/receipts/api"
)

func TestParseToken(t *testing.T) {
	for tok, ok := range map[string]bool{
		"AAAAAAAAAAAAAAAAAAAAAA":               true,
		"abcdefghijklmnopqrstu-":               false, // last char must leave the padding bits zero
		"abcdefghijklmnopqrstuA":               true,
		"AAAAAAAAAAAAAAAAAAAAA":                false,
		"AAAAAAAAAAAAAAAAAAAAAAA":              false,
		"AAAAAAAAAAAAAAAAAAAA+/":               false,
		"0195f3a2-0000-7000-8000-000000000000": false,
		strings.Repeat("A", 21) + "=":          false,
	} {
		if api.ParseToken(tok) != ok {
			t.Errorf("ParseToken(%q) = %v", tok, !ok)
		}
	}
	if h := api.HashToken("AAAAAAAAAAAAAAAAAAAAAA"); len(h) != 64 || h == api.HashToken("AAAAAAAAAAAAAAAAAAAAAB") {
		t.Fatalf("hash %q", h)
	}
}

func TestTrimQty(t *testing.T) {
	for in, want := range map[string]string{"2.000": "2", "1.500": "1.5", "0.125": "0.125", "3": "3", "10.010": "10.01"} {
		if got := trimQty(in); got != want {
			t.Errorf("trimQty(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestModifierNames(t *testing.T) {
	got := modifierNames([]byte(`[{"name":"Es sedikit","price_delta":0},"Pedas",{"group_name":"x"},42]`))
	if strings.Join(got, "|") != "Es sedikit|Pedas" {
		t.Fatalf("%v", got)
	}
	if got := modifierNames([]byte(`not json`)); len(got) != 0 {
		t.Fatalf("%v", got)
	}
}

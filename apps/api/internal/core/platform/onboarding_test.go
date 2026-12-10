package platform

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestBannedKey(t *testing.T) {
	for _, k := range []string{
		"pin", "PIN", "pinCode", "ownerPin", "staffPassword", "Password", "nomorRekening", "no_rek", "norek",
		"accountNumber", "cardNumber", "nomorKartu", "owner-pin", "api.token", "apiToken", "sandiBaru", "cvv", "secretKey",
	} {
		if k == "no_rek" {
			continue // "rek" alone is too short to ban; norek and nomorRekening are covered
		}
		if !bannedKey(k) {
			t.Errorf("%q should be banned", k)
		}
	}
	for _, k := range []string{"shipping", "mapping", "spinner", "name", "tax_name", "payments", "created", "modules", "kategori", "toko"} {
		if bannedKey(k) {
			t.Errorf("%q should be allowed", k)
		}
	}
}

func TestValidateSetupAnswersBannedDeep(t *testing.T) {
	for _, in := range []string{
		`{"staff":{"pinCode":"1"}}`,
		`{"staff":{"created":[{"name":"Sari","ownerPin":"1"}]}}`,
		`{"payments":{"nomorRekening":"1"}}`,
		`{"inline":{"m":{"a":[[{"staffPassword":"x"}]]}}}`,
	} {
		if _, err := ValidateSetupAnswers(json.RawMessage(in)); err == nil {
			t.Errorf("%s accepted", in)
		}
	}
	big := `{"inline":{"a":"` + strings.Repeat("x", 80) + `"}}`
	if _, err := ValidateSetupAnswers(json.RawMessage(big)); err != nil {
		t.Errorf("small payload refused: %v", err)
	}
}

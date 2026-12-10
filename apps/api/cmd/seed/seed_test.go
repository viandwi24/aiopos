package main

import (
	"fmt"
	"strings"
	"testing"

	"pos/api/internal/platform/auth"
)

// testEnv is a complete, valid environment. The values are throwaway test data.
func testEnv() map[string]string {
	return map[string]string{
		EnvAccountPassword: "tes-sandi-seed-0001",
		EnvPINOwner:        "480261",
		EnvPINManager:      "593172",
		EnvPINSupervisor:   "604283",
		EnvPINCashier:      "7314",
		EnvPINCashier2:     "825495",
	}
}

func getter(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestLoadSecretsAcceptsAValidEnvironment(t *testing.T) {
	m := testEnv()
	m[EnvPINInactive] = "9153"
	_, tok := auth.NewDeviceToken()
	_ = tok
	token, _ := auth.NewDeviceToken()
	m[EnvDeviceToken] = token
	s, err := LoadSecrets(getter(m))
	if err != nil {
		t.Fatal(err)
	}
	if s.PIN(pinCashier) != "7314" || s.PIN(pinInactive) != "9153" || s.DeviceToken != token {
		t.Fatalf("values not carried over")
	}
}

func TestLoadSecretsReportsEveryProblemWithoutValues(t *testing.T) {
	m := map[string]string{
		EnvAccountPassword: "short",
		EnvPINOwner:        "1234",   // owner needs six digits
		EnvPINManager:      "12a456", // not digits
		EnvPINSupervisor:   "604283",
		EnvPINCashier:      "604283", // same as the supervisor
		// SEED_PIN_CASHIER2 missing
		EnvDeviceToken: "not-a-token",
	}
	_, err := LoadSecrets(getter(m))
	if err == nil {
		t.Fatal("want errors")
	}
	msg := err.Error()
	for _, want := range []string{EnvAccountPassword, EnvPINOwner, EnvPINManager, EnvPINCashier, EnvPINCashier2, EnvDeviceToken} {
		if !strings.Contains(msg, want) {
			t.Errorf("error does not name %s:\n%s", want, msg)
		}
	}
	for _, leak := range []string{"short", "1234", "12a456", "604283", "not-a-token"} {
		if strings.Contains(msg, leak) {
			t.Errorf("error repeats a value (%q):\n%s", leak, msg)
		}
	}
}

func TestSecretsNeverFormatTheirValues(t *testing.T) {
	s, err := LoadSecrets(getter(testEnv()))
	if err != nil {
		t.Fatal(err)
	}
	for _, out := range []string{fmt.Sprintf("%v", s), fmt.Sprintf("%+v", s), fmt.Sprintf("%#v", s), fmt.Sprint(s)} {
		for _, v := range testEnv() {
			if strings.Contains(out, v) {
				t.Fatalf("formatted Secrets shows a value: %s", out)
			}
		}
	}
}

func TestCheckEnvironmentRefusesProduction(t *testing.T) {
	for _, ok := range []string{"", "dev", "staging", "DEV"} {
		if err := CheckEnvironment(ok); err != nil {
			t.Errorf("%q refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"production", "Production", "prod", "test"} {
		if err := CheckEnvironment(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestRunRefusesProductionBeforeAnyWork(t *testing.T) {
	m := testEnv()
	m["APP_ENV"] = "production"
	m["DATABASE_URL"] = "postgres://invalid.invalid/none"
	if err := run([]string{"reset"}, getter(m), nil); err == nil || !strings.Contains(err.Error(), "production") {
		t.Fatalf("want a refusal naming production, got %v", err)
	}
}

func TestPlanIsConsistent(t *testing.T) {
	ids := map[string]string{}
	for _, b := range plan() {
		cats := map[string]bool{}
		for _, c := range b.categories {
			cats[c.key] = true
		}
		groups := map[string]bool{}
		for _, g := range b.groups {
			groups[g.key] = true
		}
		for _, it := range b.items {
			if !cats[it.category] {
				t.Errorf("%s/%s: unknown category %q", b.key, it.key, it.category)
			}
			for _, g := range it.groups {
				if !groups[g] {
					t.Errorf("%s/%s: unknown option group %q", b.key, it.key, g)
				}
			}
			if it.track && (it.stock == "" || it.minStock == "") {
				t.Errorf("%s/%s: tracked without stock levels", b.key, it.key)
			}
			if prev, dup := ids[sid(b.key, "product", it.key).String()]; dup {
				t.Errorf("duplicate id with %s", prev)
			}
			ids[sid(b.key, "product", it.key).String()] = b.key + "/" + it.key
		}
		owners, pins := 0, map[pinKind]bool{}
		for _, p := range b.people {
			if p.role == auth.RoleOwner {
				owners++
			}
			if p.account != "" {
				if _, ok := accountByKey(p.account); !ok {
					t.Errorf("%s/%s: unknown account", b.key, p.key)
				}
			}
			if pins[p.pin] {
				t.Errorf("%s: two people share the PIN of kind %d", b.key, p.pin)
			}
			pins[p.pin] = true
			if lo, hi := pinLen(p.pin); p.role != auth.RoleCashier && (lo != 6 || hi != 6) {
				t.Errorf("%s/%s: a %s needs a six digit PIN", b.key, p.key, p.role)
			}
		}
		if owners != 1 {
			t.Errorf("%s: want one owner, have %d", b.key, owners)
		}
		if len(b.people) > 0 && b.people[0].key != b.owner {
			t.Errorf("%s: owner key %q is not the first person", b.key, b.owner)
		}
	}
}

// The numbers of seed-spec sections 7 and 8 rest on these prices; QA compares receipts to them.
func TestCatalogOfBusinessAKeepsTheSpecNumbers(t *testing.T) {
	a := planA()
	price := map[string]int64{}
	for _, it := range a.items {
		price[it.key] = it.price
	}
	// H1: 2 x P1 + 1 x P4 = 72.000 before tax; H4: P1 + P7 = 27.000
	if got := 2*price["p1"] + price["p4"]; got != 72000 {
		t.Errorf("H1 subtotal %d", got)
	}
	if got := price["p1"] + price["p7"]; got != 27000 {
		t.Errorf("H4 subtotal %d", got)
	}
	if len(a.items) < 20 {
		t.Errorf("want at least 20 products for the demo, have %d", len(a.items))
	}
	if a.settings.taxRateBP != 1100 || a.settings.varianceThreshold != 5000 {
		t.Errorf("settings %+v", a.settings)
	}
	for _, it := range a.items {
		switch it.key {
		case "p7":
			if !it.taxExempt || it.barcode != "8990000000017" || it.sku != "SKU-AIR600" {
				t.Errorf("p7 %+v", it)
			}
		case "p8":
			if it.stock != "4" || it.minStock != "5" {
				t.Errorf("p8 must start below its warning level: %+v", it)
			}
		}
	}
}

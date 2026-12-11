package config

import (
	"encoding/base64"
	"strings"
	"testing"
)

// CORE-38: Piti settings. Dev is usable with nothing set; outside dev the dev defaults are refused.

func TestPitiDevDefaults(t *testing.T) {
	c, err := Load(env(map[string]string{"DATABASE_URL": "postgres://x"}))
	if err != nil {
		t.Fatal(err)
	}
	p := c.Payments
	if p.PitiConfigured() || p.PitiFake || !p.PitiOwnEnabled || !p.CredentialsKeys.Enabled() {
		t.Fatalf("dev: no platform key, fake off, own keys on with a dev master key: %+v", p)
	}
	if c.PaymentProvider != PaymentProviderMock {
		t.Fatalf("mock stays the default, got %q", c.PaymentProvider)
	}
}

func TestPitiFakeIsDevOnly(t *testing.T) {
	dev, err := Load(env(map[string]string{"DATABASE_URL": "postgres://x", "PITI_FAKE": "true"}))
	if err != nil || !dev.Payments.PitiFake || !dev.Payments.PitiConfigured() {
		t.Fatalf("dev fake: %+v %v", dev.Payments, err)
	}
	staging := map[string]string{"APP_ENV": "staging", "DATABASE_URL": "postgres://x", "SESSION_SECRET": strings.Repeat("s", MinSessionSecretBytes),
		"OTP_FIXED_CODE": "424242", "PITI_FAKE": "true"}
	if _, err := Load(env(staging)); err == nil || !strings.Contains(err.Error(), "PITI_FAKE") {
		t.Fatalf("fake outside dev must fail, got %v", err)
	}
}

func TestPitiOutsideDev(t *testing.T) {
	base := map[string]string{"APP_ENV": "staging", "DATABASE_URL": "postgres://x", "SESSION_SECRET": strings.Repeat("s", MinSessionSecretBytes),
		"OTP_FIXED_CODE": "424242"}
	with := func(kv ...string) map[string]string {
		m := map[string]string{}
		for k, v := range base {
			m[k] = v
		}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return m
	}
	c, err := Load(env(base))
	if err != nil || c.Payments.PitiOwnEnabled || c.Payments.PitiConfigured() {
		t.Fatalf("staging default: piti off, own keys off: %+v %v", c.Payments, err)
	}
	if _, err := Load(env(with("PITI_API_KEY", "lbp_test_x"))); err == nil || !strings.Contains(err.Error(), "PITI_WEBHOOK_SECRET") {
		t.Fatalf("a key without a webhook secret must fail, got %v", err)
	}
	if _, err := Load(env(with("PAYMENT_PITI_OWN_ENABLED", "true"))); err == nil || !strings.Contains(err.Error(), "PAYMENT_CREDENTIALS_KEY") {
		t.Fatalf("own keys without a master key must fail, got %v", err)
	}
	prod := with("APP_ENV", "production", "PITI_API_KEY", "lbp_test_x", "PITI_WEBHOOK_SECRET", "whsec_0123456789abcdef0123")
	if _, err := Load(env(prod)); err == nil || !strings.Contains(err.Error(), "live key") {
		t.Fatalf("a test platform key in production must fail, got %v", err)
	}
	if _, err := Load(env(with("PITI_BASE_URL", "http://piti.example.test"))); err == nil || !strings.Contains(err.Error(), "PITI_BASE_URL") {
		t.Fatalf("plain http outside dev must fail, got %v", err)
	}
	key := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32)))
	ok, err := Load(env(with("PAYMENT_PITI_OWN_ENABLED", "true", "PAYMENT_CREDENTIALS_KEY", key, "PITI_API_KEY", "lbp_live_x",
		"PITI_WEBHOOK_SECRET", "whsec_0123456789abcdef0123")))
	if err != nil || !ok.Payments.PitiOwnEnabled || !ok.Payments.CredentialsKeys.Enabled() || !ok.Payments.PitiConfigured() {
		t.Fatalf("valid staging setup: %+v %v", ok.Payments, err)
	}
	if bad, err := Load(env(with("PAYMENT_PITI_OWN_ENABLED", "true", "PAYMENT_CREDENTIALS_KEY", "not-base64!!"))); err == nil {
		t.Fatalf("a malformed master key must fail: %+v", bad.Payments)
	}
}

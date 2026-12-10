package config

import (
	"log/slog"
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestLoadDevDefaults(t *testing.T) {
	c, err := Load(env(map[string]string{"DATABASE_URL": "postgres://x"}))
	if err != nil {
		t.Fatal(err)
	}
	if c.Env != EnvDev || c.Port != "8080" || !c.MigrateOnStart {
		t.Fatalf("unexpected defaults: %+v", c)
	}
	if c.SessionSecret == "" {
		t.Fatal("dev gets a local session secret")
	}
}

func TestLoadRequiresDatabaseURL(t *testing.T) {
	if _, err := Load(env(nil)); err == nil || !strings.Contains(err.Error(), "DATABASE_URL") {
		t.Fatalf("want DATABASE_URL error, got %v", err)
	}
}

func TestLoadStrictOutsideDev(t *testing.T) {
	base := map[string]string{"APP_ENV": "staging", "DATABASE_URL": "postgres://x"}
	if _, err := Load(env(base)); err == nil || !strings.Contains(err.Error(), "SESSION_SECRET") {
		t.Fatalf("staging without secret must fail, got %v", err)
	}
	base["SESSION_SECRET"] = devSessionSecret
	if _, err := Load(env(base)); err == nil {
		t.Fatal("the example secret must be rejected outside dev")
	}
	base["SESSION_SECRET"] = strings.Repeat("s", MinSessionSecretBytes)
	base["OTP_FIXED_CODE"] = "424242"
	c, err := Load(env(base))
	if err != nil {
		t.Fatal(err)
	}
	if !c.MigrateOnStart {
		t.Fatal("staging migrates on start by default")
	}
}

func TestLoadProductionDoesNotMigrateByDefault(t *testing.T) {
	c, err := Load(env(map[string]string{
		"APP_ENV": "production", "DATABASE_URL": "postgres://x", "SESSION_SECRET": strings.Repeat("s", 40),
	}))
	// Production cannot start yet (no real OTP provider), but the rest of the config is read.
	if err == nil || !strings.Contains(err.Error(), "OTP provider") {
		t.Fatalf("production must refuse the mock OTP, got %v", err)
	}
	if c.MigrateOnStart {
		t.Fatal("production must not migrate on start unless asked")
	}
}

func TestLoadOTPModes(t *testing.T) {
	base := func(extra map[string]string) map[string]string {
		m := map[string]string{"DATABASE_URL": "postgres://x"}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	c, err := Load(env(base(nil)))
	if err != nil || c.OTPMode != OTPModeLog || c.OTPFixedCode != "" {
		t.Fatalf("dev defaults to the log mock: %+v %v", c, err)
	}
	c, err = Load(env(base(map[string]string{"OTP_MODE": "fixed"})))
	if err != nil || c.OTPFixedCode != DefaultFixedOTP {
		t.Fatalf("dev may use the public default code: %+v %v", c, err)
	}
	staging := base(map[string]string{"APP_ENV": "staging", "SESSION_SECRET": strings.Repeat("s", 40)})
	if _, err = Load(env(staging)); err == nil || !strings.Contains(err.Error(), "OTP_FIXED_CODE is required") {
		t.Fatalf("staging without OTP_FIXED_CODE must refuse to start, got %v", err)
	}
	staging["OTP_FIXED_CODE"] = "424242"
	if c, err = Load(env(staging)); err != nil || c.OTPMode != OTPModeFixed || c.OTPFixedCode != "424242" {
		t.Fatalf("configurable: %+v %v", c, err)
	}
	for name, extra := range map[string]map[string]string{
		"unknown mode":      {"OTP_MODE": "sms"},
		"short fixed code":  {"OTP_MODE": "fixed", "OTP_FIXED_CODE": "123"},
		"letters":           {"OTP_MODE": "fixed", "OTP_FIXED_CODE": "12345a"},
		"code without mode": {"OTP_MODE": "log", "OTP_FIXED_CODE": "123456"},
	} {
		if _, err := Load(env(base(extra))); err == nil || !strings.Contains(err.Error(), "OTP_") {
			t.Errorf("%s must be rejected, got %v", name, err)
		}
	}
}

func TestLoadReportsAllProblemsTogether(t *testing.T) {
	_, err := Load(env(map[string]string{"APP_ENV": "qa", "PORT": "abc", "MIGRATE_ON_START": "maybe"}))
	if err == nil {
		t.Fatal("expected errors")
	}
	for _, want := range []string{"APP_ENV", "PORT", "DATABASE_URL", "MIGRATE_ON_START"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error should mention %s: %v", want, err)
		}
	}
}

func TestLogValueHidesSecrets(t *testing.T) {
	c := Config{SessionSecret: "very-secret-value", DatabaseURL: "postgres://user:pw@host/db", LogLevel: slog.LevelInfo}
	out := c.LogValue().String()
	if strings.Contains(out, "very-secret-value") || strings.Contains(out, "pw@host") {
		t.Fatalf("secret leaked: %s", out)
	}
}

func TestLoadCORSOrigins(t *testing.T) {
	c, err := Load(env(map[string]string{"DATABASE_URL": "postgres://x", "CORS_ALLOWED_ORIGINS": "https://a.example.com, https://b.example.com"}))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.CORSAllowedOrigins) != 2 || c.CORSAllowedOrigins[1] != "https://b.example.com" {
		t.Fatalf("origins %v", c.CORSAllowedOrigins)
	}
	c, err = Load(env(map[string]string{"DATABASE_URL": "postgres://x"}))
	if err != nil || len(c.CORSAllowedOrigins) != 0 {
		t.Fatalf("default is CORS off: %v %v", c.CORSAllowedOrigins, err)
	}
	if _, err = Load(env(map[string]string{"DATABASE_URL": "postgres://x", "CORS_ALLOWED_ORIGINS": "*"})); err == nil || !strings.Contains(err.Error(), "CORS_ALLOWED_ORIGINS") {
		t.Fatalf("wildcard must be refused: %v", err)
	}
}

func TestSyncFutureTolerance(t *testing.T) {
	base := map[string]string{"DATABASE_URL": "postgres://x"}
	c, err := Load(env(base))
	if err != nil || c.SyncFutureTolerance != DefaultSyncFutureTolerance {
		t.Fatalf("default: %v %v", c.SyncFutureTolerance, err)
	}
	base["SYNC_FUTURE_TOLERANCE"] = "3m"
	if c, err = Load(env(base)); err != nil || c.SyncFutureTolerance.Minutes() != 3 {
		t.Fatalf("3m: %v %v", c.SyncFutureTolerance, err)
	}
	for _, bad := range []string{"soon", "0s", "-5m", "48h"} {
		base["SYNC_FUTURE_TOLERANCE"] = bad
		if _, err := Load(env(base)); err == nil || !strings.Contains(err.Error(), "SYNC_FUTURE_TOLERANCE") {
			t.Fatalf("%q must be refused, got %v", bad, err)
		}
	}
}

func TestClientIPHeader(t *testing.T) {
	base := map[string]string{"DATABASE_URL": "postgres://x"}
	if c, err := Load(env(base)); err != nil || c.ClientIPHeader != "" {
		t.Fatalf("default is none: %q %v", c.ClientIPHeader, err)
	}
	base["CLIENT_IP_HEADER"] = "cf-connecting-ip"
	if c, err := Load(env(base)); err != nil || c.ClientIPHeader != "Cf-Connecting-Ip" {
		t.Fatalf("canonical form: %q %v", c.ClientIPHeader, err)
	}
	for _, bad := range []string{"CF Connecting", "X:Y", "a\nb"} {
		base["CLIENT_IP_HEADER"] = bad
		if _, err := Load(env(base)); err == nil || !strings.Contains(err.Error(), "CLIENT_IP_HEADER") {
			t.Fatalf("%q must be refused, got %v", bad, err)
		}
	}
}

func TestProxyHops(t *testing.T) {
	base := map[string]string{"DATABASE_URL": "postgres://x"}
	if c, err := Load(env(base)); err != nil || c.ProxyHops != 0 {
		t.Fatalf("default is 0 (use the TCP peer): %v %v", c.ProxyHops, err)
	}
	base["TRUSTED_PROXY_HOPS"] = "2"
	if c, err := Load(env(base)); err != nil || c.ProxyHops != 2 {
		t.Fatalf("2: %v %v", c.ProxyHops, err)
	}
	for _, bad := range []string{"-1", "many", "9"} {
		base["TRUSTED_PROXY_HOPS"] = bad
		if _, err := Load(env(base)); err == nil || !strings.Contains(err.Error(), "TRUSTED_PROXY_HOPS") {
			t.Fatalf("%q must be refused, got %v", bad, err)
		}
	}
}

func TestDeviceIdleDays(t *testing.T) {
	base := map[string]string{"DATABASE_URL": "postgres://x"}
	if c, err := Load(env(base)); err != nil || c.DeviceIdleAfter != 3*24*time.Hour {
		t.Fatalf("default is 3 days: %v %v", c.DeviceIdleAfter, err)
	}
	base["DEVICE_IDLE_DAYS"] = "7"
	if c, err := Load(env(base)); err != nil || c.DeviceIdleAfter != 7*24*time.Hour {
		t.Fatalf("7: %v %v", c.DeviceIdleAfter, err)
	}
	for _, bad := range []string{"0", "-1", "week", "366", "1.5"} {
		base["DEVICE_IDLE_DAYS"] = bad
		if _, err := Load(env(base)); err == nil || !strings.Contains(err.Error(), "DEVICE_IDLE_DAYS") {
			t.Fatalf("%q must be refused, got %v", bad, err)
		}
	}
}

func TestAccountAndPlanLimits(t *testing.T) {
	base := map[string]string{"DATABASE_URL": "postgres://x"}
	c, err := Load(env(base))
	if err != nil || c.MaxBusinessesPerAccount != 10 || c.FreePlanMaxOutlets != 1 {
		t.Fatalf("defaults are 10 businesses and 1 outlet: %+v %v", c, err)
	}
	base["MAX_BUSINESSES_PER_ACCOUNT"], base["FREE_PLAN_MAX_OUTLETS"] = "3", "2"
	if c, err = Load(env(base)); err != nil || c.MaxBusinessesPerAccount != 3 || c.FreePlanMaxOutlets != 2 {
		t.Fatalf("set values are used: %+v %v", c, err)
	}
	for key, bad := range map[string][]string{
		"MAX_BUSINESSES_PER_ACCOUNT": {"0", "-1", "many", "1001"},
		"FREE_PLAN_MAX_OUTLETS":      {"0", "x", "101"},
	} {
		for _, v := range bad {
			b := map[string]string{"DATABASE_URL": "postgres://x", key: v}
			if _, err := Load(env(b)); err == nil || !strings.Contains(err.Error(), key) {
				t.Fatalf("%s=%q must be refused, got %v", key, v, err)
			}
		}
	}
}

func TestLoadPaymentProvider(t *testing.T) {
	env := func(kv map[string]string) func(string) string { return func(k string) string { return kv[k] } }
	base := func(extra map[string]string) map[string]string {
		m := map[string]string{"DATABASE_URL": "postgres://x", "SESSION_SECRET": strings.Repeat("s", 40), "APP_ENV": "staging", "OTP_FIXED_CODE": "424242"}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	c, err := Load(env(map[string]string{"DATABASE_URL": "postgres://x"}))
	if err != nil || c.PaymentProvider != PaymentProviderMock || c.PaymentMockWebhookSecret == "" || c.PaymentIntentTTL != DefaultPaymentIntentTTL {
		t.Fatalf("dev: %+v %v", c, err)
	}
	if c, err := Load(env(base(nil))); err != nil || c.PaymentProvider != PaymentProviderNone {
		t.Fatalf("staging without secret: provider %q, err %v", c.PaymentProvider, err)
	}
	if _, err := Load(env(base(map[string]string{"PAYMENT_PROVIDER": "mock"}))); err == nil {
		t.Fatal("staging mock without secret must fail")
	}
	if _, err := Load(env(base(map[string]string{"PAYMENT_MOCK_WEBHOOK_SECRET": devMockWebhookSecret}))); err == nil {
		t.Fatal("staging with the dev secret must fail")
	}
	if c, err := Load(env(base(map[string]string{"PAYMENT_MOCK_WEBHOOK_SECRET": strings.Repeat("m", 20), "PAYMENT_INTENT_TTL": "5m"}))); err != nil ||
		c.PaymentProvider != PaymentProviderMock || c.PaymentIntentTTL != 5*time.Minute {
		t.Fatalf("staging with secret: %+v %v", c, err)
	}
	for _, bad := range []map[string]string{{"PAYMENT_PROVIDER": "acme"}, {"PAYMENT_ORPHAN_AFTER": "10s"}} {
		if _, err := Load(env(base(bad))); err == nil {
			t.Fatalf("%v must fail", bad)
		}
	}
}

func TestLoadBroadcastTokenKeys(t *testing.T) {
	m := map[string]string{"DATABASE_URL": "postgres://x"}
	c, err := Load(env(m))
	if err != nil || c.BroadcastTokenSecret == "" || c.BroadcastTokenSecret == c.SessionSecret || c.BroadcastTokenKeyID != "k1" {
		t.Fatalf("dev defaults: %v %q %q", err, c.BroadcastTokenSecret, c.BroadcastTokenKeyID)
	}
	m["BROADCAST_TOKEN_SECRET"] = strings.Repeat("n", 40)
	m["BROADCAST_TOKEN_KEY_ID"] = "k2"
	m["BROADCAST_TOKEN_OLD_KEYS"] = "k1:" + strings.Repeat("o", 40)
	c, err = Load(env(m))
	if err != nil || c.BroadcastTokenKeyID != "k2" || c.BroadcastTokenOldKeys["k1"] != strings.Repeat("o", 40) {
		t.Fatalf("rotation: %v %+v", err, c.BroadcastTokenOldKeys)
	}
	for name, old := range map[string]string{
		"short secret": "k1:short", "no id": ":" + strings.Repeat("o", 40), "same id as current": "k2:" + strings.Repeat("o", 40),
		"twice": "k1:" + strings.Repeat("o", 40) + ",k1:" + strings.Repeat("p", 40),
	} {
		m["BROADCAST_TOKEN_OLD_KEYS"] = old
		if _, err := Load(env(m)); err == nil || !strings.Contains(err.Error(), "BROADCAST_TOKEN_OLD_KEYS") {
			t.Errorf("%s accepted: %v", name, err)
		}
	}
}

func TestLoadBroadcastTokenSecretOnlyWhenConfigured(t *testing.T) {
	base := map[string]string{"APP_ENV": "staging", "DATABASE_URL": "postgres://x", "SESSION_SECRET": strings.Repeat("s", 40), "OTP_FIXED_CODE": "424242"}
	if _, err := Load(env(base)); err != nil {
		t.Fatalf("a deployment that does not use crm.broadcast needs no link secret: %v", err)
	}
	base["BROADCAST_WEB_BASE_URL"] = "https://web.example.test"
	if _, err := Load(env(base)); err == nil || !strings.Contains(err.Error(), "BROADCAST_TOKEN_SECRET must be at least") {
		t.Fatalf("a configured module without a link secret must fail: %v", err)
	}
	base["BROADCAST_TOKEN_SECRET"] = strings.Repeat("s", 40)
	if _, err := Load(env(base)); err == nil || !strings.Contains(err.Error(), "must differ from SESSION_SECRET") {
		t.Fatalf("the link secret must not be the session secret: %v", err)
	}
	base["BROADCAST_TOKEN_SECRET"] = strings.Repeat("b", 40)
	if _, err := Load(env(base)); err != nil {
		t.Fatal(err)
	}
}

func TestLoadWebhookSecretKeys(t *testing.T) {
	m := map[string]string{"DATABASE_URL": "postgres://x"}
	c, err := Load(env(m))
	if err != nil || c.WebhookSecret == "" || c.WebhookSecret == c.SessionSecret || c.WebhookSecretKeyID != "k1" {
		t.Fatalf("dev defaults: %v %q %q", err, c.WebhookSecret, c.WebhookSecretKeyID)
	}
	m["WEBHOOK_SECRET"] = strings.Repeat("n", 40)
	m["WEBHOOK_SECRET_KEY_ID"] = "k2"
	m["WEBHOOK_SECRET_OLD_KEYS"] = "k1:" + strings.Repeat("o", 40)
	c, err = Load(env(m))
	if err != nil || c.WebhookSecretKeyID != "k2" || c.WebhookSecretOldKeys["k1"] != strings.Repeat("o", 40) {
		t.Fatalf("rotation: %v %+v", err, c.WebhookSecretOldKeys)
	}
	for name, old := range map[string]string{
		"short secret": "k1:short", "no id": ":" + strings.Repeat("o", 40), "same id as current": "k2:" + strings.Repeat("o", 40),
		"twice": "k1:" + strings.Repeat("o", 40) + ",k1:" + strings.Repeat("p", 40),
	} {
		m["WEBHOOK_SECRET_OLD_KEYS"] = old
		if _, err := Load(env(m)); err == nil || !strings.Contains(err.Error(), "WEBHOOK_SECRET_OLD_KEYS") {
			t.Errorf("%s accepted: %v", name, err)
		}
	}
	delete(m, "WEBHOOK_SECRET_OLD_KEYS")
	m["WEBHOOK_SECRET"] = "short"
	if _, err := Load(env(m)); err == nil || !strings.Contains(err.Error(), "WEBHOOK_SECRET must be at least") {
		t.Fatalf("short secret: %v", err)
	}
	// Outside dev it is optional (webhooks stay off), but never the session secret or the dev default.
	base := map[string]string{"APP_ENV": "staging", "DATABASE_URL": "postgres://x", "SESSION_SECRET": strings.Repeat("s", 40), "OTP_FIXED_CODE": "424242"}
	c, err = Load(env(base))
	if err != nil && strings.Contains(err.Error(), "WEBHOOK_SECRET") || c.WebhookSecret != "" {
		t.Fatalf("staging without the secret: %v %q", err, c.WebhookSecret)
	}
	base["WEBHOOK_SECRET"] = strings.Repeat("s", 40)
	if _, err := Load(env(base)); err == nil || !strings.Contains(err.Error(), "WEBHOOK_SECRET must differ from SESSION_SECRET") {
		t.Fatalf("the session secret reused: %v", err)
	}
	base["WEBHOOK_SECRET"] = devWebhookSecret
	if _, err := Load(env(base)); err == nil || !strings.Contains(err.Error(), "dev default") {
		t.Fatalf("the dev default outside dev: %v", err)
	}
}

func TestLoadInvoiceAIProvider(t *testing.T) {
	dev := map[string]string{"DATABASE_URL": "postgres://x"}
	if c, err := Load(env(dev)); err != nil || c.InvoiceAIProvider != "mock" {
		t.Fatalf("dev default: %q %v", c.InvoiceAIProvider, err)
	}
	staging := map[string]string{"APP_ENV": "staging", "DATABASE_URL": "postgres://x", "SESSION_SECRET": strings.Repeat("s", MinSessionSecretBytes), "OTP_FIXED_CODE": "424242"}
	if c, err := Load(env(staging)); err != nil || c.InvoiceAIProvider != "none" {
		t.Fatalf("staging default: %q %v", c.InvoiceAIProvider, err)
	}
	staging["INVOICE_AI_PROVIDER"] = "MOCK"
	if c, err := Load(env(staging)); err != nil || c.InvoiceAIProvider != "mock" {
		t.Fatalf("staging mock: %q %v", c.InvoiceAIProvider, err)
	}
	staging["INVOICE_AI_PROVIDER"] = "acme"
	if _, err := Load(env(staging)); err == nil || !strings.Contains(err.Error(), "INVOICE_AI_PROVIDER") {
		t.Fatalf("unknown provider: %v", err)
	}
	prod := map[string]string{"APP_ENV": "production", "DATABASE_URL": "postgres://x", "SESSION_SECRET": strings.Repeat("s", MinSessionSecretBytes), "INVOICE_AI_PROVIDER": "mock"}
	if _, err := Load(env(prod)); err == nil || !strings.Contains(err.Error(), "INVOICE_AI_PROVIDER=mock is not allowed in production") {
		t.Fatalf("production mock: %v", err)
	}
}

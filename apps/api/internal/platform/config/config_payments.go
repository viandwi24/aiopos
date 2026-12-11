package config

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"pos/api/internal/platform/secretbox"
)

// Piti by Layerbeat and the encrypted own-keys storage (CORE-38, ADR-0023). Platform credentials live in
// the environment only; a business's own keys live encrypted in the database under PAYMENT_CREDENTIALS_KEY.

// DefaultPitiBaseURL is the single API host of Piti for both modes; the key decides test or live
// (docs/research/piti-gateway.md section 4).
const DefaultPitiBaseURL = "https://pay.piti.id"

// devPitiWebhookSecret and devCredentialsKeySeed are dev-only defaults, like the mock webhook secrets:
// refused outside dev.
const (
	devPitiAPIKey         = "lbp_test_devfakepitikeylocalonly"
	devPitiWebhookSecret  = "whsec_dev-fake-piti-webhook-secret-local-only"
	devCredentialsKeySeed = "dev-payment-credentials-key-local-only"
	defaultCredentialsID  = "k1"
)

// PaymentsConfig is everything the Piti adapter and the own-keys module need from the environment.
type PaymentsConfig struct {
	// PitiAPIKey and PitiWebhookSecret are the platform credentials (PITI_API_KEY, PITI_WEBHOOK_SECRET). Empty
	// API key: the provider "piti" is not registered.
	PitiAPIKey        string
	PitiWebhookSecret string
	// PitiBaseURL is the API host (PITI_BASE_URL); tests and the dev fake point it elsewhere.
	PitiBaseURL string
	// PitiFake starts an in-process fake Piti server in dev (PITI_FAKE=true) so the till and the e2e tests run
	// without a real key. Never outside dev.
	PitiFake bool
	// PitiOwnEnabled switches on the own-keys feature of the server (PAYMENT_PITI_OWN_ENABLED): it needs the master key.
	PitiOwnEnabled bool
	// CredentialsKeys seals and opens a business's own gateway keys; nil when PitiOwnEnabled is false.
	CredentialsKeys *secretbox.Box
}

// PitiConfigured reports whether the platform provider "piti" is registered.
func (p PaymentsConfig) PitiConfigured() bool { return p.PitiAPIKey != "" }

// devCredentialsKey derives the fixed dev master key.
func devCredentialsKey() string {
	sum := sha256.Sum256([]byte(devCredentialsKeySeed))
	return base64.StdEncoding.EncodeToString(sum[:])
}

func loadPayments(get func(key, def string) string, env string, pitiDefault bool, errs *[]error) PaymentsConfig {
	var p PaymentsConfig
	add := func(e error) { *errs = append(*errs, e) }
	dev := env == EnvDev

	p.PitiBaseURL = strings.TrimRight(get("PITI_BASE_URL", DefaultPitiBaseURL), "/")
	if u, err := url.Parse(p.PitiBaseURL); err != nil || u.Host == "" || (u.Scheme != "https" && !(u.Scheme == "http" && (dev || isLoopback(u.Hostname())))) {
		add(errors.New("PITI_BASE_URL must be an https URL (http only for localhost)"))
	}
	if v, err := strconv.ParseBool(get("PITI_FAKE", "false")); err != nil {
		add(fmt.Errorf("PITI_FAKE must be true or false: %w", err))
	} else {
		p.PitiFake = v
	}
	if p.PitiFake && !dev {
		add(errors.New("PITI_FAKE is only allowed in dev"))
	}

	p.PitiAPIKey = get("PITI_API_KEY", "")
	p.PitiWebhookSecret = get("PITI_WEBHOOK_SECRET", "")
	if p.PitiFake && dev {
		if p.PitiAPIKey == "" {
			p.PitiAPIKey = devPitiAPIKey
		}
		if p.PitiWebhookSecret == "" {
			p.PitiWebhookSecret = devPitiWebhookSecret
		}
	}
	switch {
	case p.PitiAPIKey == "" && pitiDefault:
		add(errors.New("PITI_API_KEY is required when PAYMENT_PROVIDER=piti"))
	case p.PitiAPIKey != "":
		if len(p.PitiWebhookSecret) < 16 {
			add(errors.New("PITI_WEBHOOK_SECRET must be at least 16 characters when PITI_API_KEY is set"))
		}
		if env == EnvProduction && strings.HasPrefix(p.PitiAPIKey, "lbp_test_") {
			add(errors.New("PITI_API_KEY must be a live key (lbp_live_...) in production: a test key moves no real money"))
		}
		if !dev && (p.PitiAPIKey == devPitiAPIKey || p.PitiWebhookSecret == devPitiWebhookSecret) {
			add(errors.New("PITI_API_KEY and PITI_WEBHOOK_SECRET must not be the dev defaults outside dev"))
		}
	}

	// Own keys (module piti_own): on in dev by default; elsewhere it must be asked for, and then it needs the master key.
	if v, err := strconv.ParseBool(get("PAYMENT_PITI_OWN_ENABLED", strconv.FormatBool(dev))); err != nil {
		add(fmt.Errorf("PAYMENT_PITI_OWN_ENABLED must be true or false: %w", err))
	} else {
		p.PitiOwnEnabled = v
	}
	if p.PitiOwnEnabled {
		p.CredentialsKeys = loadCredentialsKeys(get, dev, add)
	}
	return p
}

// loadCredentialsKeys reads PAYMENT_CREDENTIALS_KEY (base64 of 32 bytes, id PAYMENT_CREDENTIALS_KEY_ID, default k1)
// and PAYMENT_CREDENTIALS_OLD_KEYS ("id=base64,id=base64": keys that may still open old values after a rotation).
func loadCredentialsKeys(get func(key, def string) string, dev bool, add func(error)) *secretbox.Box {
	raw := get("PAYMENT_CREDENTIALS_KEY", "")
	if raw == "" && dev {
		raw = devCredentialsKey()
	}
	if raw == "" {
		add(errors.New("PAYMENT_CREDENTIALS_KEY is required when PAYMENT_PITI_OWN_ENABLED=true (base64 of 32 random bytes)"))
		return nil
	}
	if !dev && raw == devCredentialsKey() {
		add(errors.New("PAYMENT_CREDENTIALS_KEY must not be the dev default outside dev"))
		return nil
	}
	id := get("PAYMENT_CREDENTIALS_KEY_ID", defaultCredentialsID)
	active, err := secretbox.ParseKey(id, raw)
	if err != nil {
		add(errors.New("PAYMENT_CREDENTIALS_KEY must be base64 of exactly 32 bytes"))
		return nil
	}
	keys := []secretbox.Key{active}
	for _, part := range strings.Split(get("PAYMENT_CREDENTIALS_OLD_KEYS", ""), ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		oid, enc, ok := strings.Cut(part, "=")
		k, kerr := secretbox.ParseKey(strings.TrimSpace(oid), strings.TrimSpace(enc))
		if !ok || kerr != nil {
			add(errors.New("PAYMENT_CREDENTIALS_OLD_KEYS must be id=base64 pairs separated by commas"))
			return nil
		}
		keys = append(keys, k)
	}
	box, err := secretbox.New(id, keys...)
	if err != nil {
		add(errors.New("PAYMENT_CREDENTIALS_KEY_ID and PAYMENT_CREDENTIALS_OLD_KEYS must name distinct keys of 1 to 32 characters (letters, digits, - and _)"))
		return nil
	}
	return box
}

func isLoopback(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

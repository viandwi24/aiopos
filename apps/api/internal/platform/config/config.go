// Package config reads the API configuration from environment variables, once, at start.
// Every variable read here must be listed in .env.example (names only, no real values).
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"pos/api/internal/platform/httpx"
	"pos/api/internal/platform/logx"
)

// Environment names. Production and staging are strict: no dev defaults for secrets.
const (
	EnvDev        = "dev"
	EnvStaging    = "staging"
	EnvProduction = "production"
)

// OTP delivery modes. Both are mocks: this phase has no real SMS, WhatsApp or email provider
// (assignment of 8 December 2026). internal/platform/auth.OTPSender is where one plugs in later.
const (
	OTPModeLog   = "log"   // the code is written to the server log (dev default)
	OTPModeFixed = "fixed" // every code is OTP_FIXED_CODE, nothing about it is logged (staging default)
)

// DefaultFixedOTP is the fixed code in dev and tests when OTP_MODE=fixed and OTP_FIXED_CODE is not
// set. Staging never uses it: a code that sits in the repository is a code everybody knows, so
// staging must be given its own OTP_FIXED_CODE and refuses to start without one.
const DefaultFixedOTP = "123456"

// MinSessionSecretBytes is the shortest accepted SESSION_SECRET outside dev.
const MinSessionSecretBytes = 32

const devSessionSecret = "change-me-32-bytes-minimum-local-only"

// devBroadcastTokenSecret is the broadcast link key in dev only; staging and production must set their own.
// devWebhookSecret protects webhook secrets in dev only; staging and production must set their own.
const devWebhookSecret = "dev-webhook-secret-local-only-32bytes!"

// devAccountingSyncSecret protects the keys of the external accounting connections in dev only.
const devAccountingSyncSecret = "dev-accounting-sync-secret-local-only-32b"

// devBroadcastTokenSecret is the broadcast link key in dev only; staging and production must set their own.
const devBroadcastTokenSecret = "dev-broadcast-token-secret-local-only-32b"

// Config is the full runtime configuration. Secrets are redacted when logged (LogValue).
type Config struct {
	Env            string
	Port           string
	PublicBaseURL  string
	DatabaseURL    string // connects as the table owner; the pool switches to db.AppRole per connection
	SessionSecret  string
	LogLevel       slog.Level
	MigrateOnStart bool
	MigrationsDir  string // empty: look for db/migrations upward from the working directory
	OTPMode        string // OTPModeLog or OTPModeFixed
	OTPFixedCode   string // six digits, only with OTPModeFixed
	// CORSAllowedOrigins are the browser origins (admin, cashier) that may call the API with the
	// session cookie. Exact matches only; empty means CORS is off.
	CORSAllowedOrigins []string
	// SyncFutureTolerance is how far ahead of the server clock a mutation's created_at may be before
	// sync flags it as clock_skew (SYNC_FUTURE_TOLERANCE, a Go duration, default 10m).
	SyncFutureTolerance time.Duration
	// ProxyHops is how many reverse proxies sit in front of the API and append to X-Forwarded-For
	// (TRUSTED_PROXY_HOPS, default 0: use the TCP peer). The pairing attempt limit counts per
	// address, so behind a proxy it must know which address is the caller's. Too high lets a
	// caller pick its own address: when unsure use the smaller number.
	ProxyHops int
	// MetricsToken is the bearer token a Prometheus scraper sends to GET /metrics (METRICS_TOKEN).
	// Empty (the default) keeps /metrics closed with 404. Never logged.
	MetricsToken string
	// DeviceIdleAfter is how long an active device may go without a sync before the admin list marks
	// it idle (DEVICE_IDLE_DAYS, default 3). Assumed, to be confirmed (issue #128).
	DeviceIdleAfter time.Duration
	// DeviceRoleLimit is how many active devices of one non-cashier role (display, kiosk) an outlet may hold
	// (DEVICE_ROLE_LIMIT, default 10; PKG-02).
	DeviceRoleLimit int
	// MaxBusinessesPerAccount is how many businesses one account may own (MAX_BUSINESSES_PER_ACCOUNT,
	// default 10). An abuse limit, assumed and to be confirmed by the user (issue #19).
	MaxBusinessesPerAccount int
	// FreePlanMaxOutlets is how many active outlets the free plan allows (FREE_PLAN_MAX_OUTLETS,
	// default 1; CORE-03 rule 2). Assumed, to be confirmed (issue #19).
	FreePlanMaxOutlets int
	// ClientIPHeader names a header that the outermost proxy sets to the caller's address and
	// always overwrites (CLIENT_IP_HEADER, e.g. CF-Connecting-IP behind Cloudflare). Empty: not
	// used. Set it only when the origin is reachable through that proxy alone.
	ClientIPHeader string
	// PaymentProvider is the QRIS provider adapter (PAYMENT_PROVIDER): "mock" (the sandbox
	// simulator, default in dev and staging, refused in production) or "none" (QRIS off, default in
	// production). Real providers are added when chosen (docs/delivery/open-questions.md Q3).
	PaymentProvider string
	// Payments is the Piti gateway and the encrypted own-keys settings (CORE-38, config_payments.go).
	Payments PaymentsConfig
	// PaymentMockWebhookSecret signs mock webhooks (PAYMENT_MOCK_WEBHOOK_SECRET). Dev has a default;
	// staging must set its own.
	PaymentMockWebhookSecret string
	// BillingProvider is the subscription billing adapter (BILLING_PROVIDER, docs/specs/billing.md):
	// "mock" (signed-webhook simulator with the admin "Tandai dibayar", default in dev, refused in
	// production) or "none" (invoices cannot be made). No real gateway is chosen yet.
	BillingProvider string
	// BillingMockWebhookSecret signs mock billing webhooks (BILLING_MOCK_WEBHOOK_SECRET). Dev has a default.
	BillingMockWebhookSecret string
	// BillingEnforce (BILLING_ENFORCE, default false): when false, trials and plan limits only inform (notice and
	// usage shown, modules stay on after a trial, nothing is refused). Prices are undecided (Q8), so the default is off.
	BillingEnforce bool
	// OnlineOrdersProvider is the online-order partner adapter (ONLINE_ORDERS_PROVIDER, module
	// sales.online_orders): "mock" (the signed-webhook simulator, default in dev, refused in production) or
	// "none" (no inbound orders). No real partner exists; they need contracts.
	OnlineOrdersProvider string
	// OnlineOrdersMockWebhookSecret signs the mock's webhooks (ONLINE_ORDERS_MOCK_WEBHOOK_SECRET). Dev has a
	// default; staging must set its own.
	OnlineOrdersMockWebhookSecret string
	// BroadcastProvider is the WhatsApp adapter of the module crm.broadcast (BROADCAST_PROVIDER): "mock" (the
	// signed-webhook simulator, default in dev, refused in production) or "none" (only the manual wa.me mode).
	// No real WhatsApp Business provider exists; it needs a BSP contract and approved templates.
	BroadcastProvider string
	// BroadcastMockWebhookSecret signs the mock's webhooks (BROADCAST_MOCK_WEBHOOK_SECRET). Dev has a default.
	BroadcastMockWebhookSecret string
	// AccountingSyncProvider is the external accounting adapter of finance.accounting (ACCOUNTING_SYNC_PROVIDER, PAR-21):
	// "mock" (the sandbox, default in dev, in staging only when ACCOUNTING_SYNC_MOCK_WEBHOOK_SECRET is set, refused in
	// production) or "none". No real provider is described; it needs a confirmed API. AccountingSyncMockWebhookSecret
	// (ACCOUNTING_SYNC_MOCK_WEBHOOK_SECRET) makes the sandbox's references. AccountingSyncSecret protects the access
	// keys of the connections at rest (ACCOUNTING_SYNC_SECRET, a key of its own; dev has a default; without it outside dev a
	// connection cannot be saved) and AccountingSyncSecretKeyID names it inside every sealed key (default "k1").
	AccountingSyncProvider          string
	AccountingSyncMockWebhookSecret string
	AccountingSyncSecret            string
	AccountingSyncSecretKeyID       string
	// BroadcastWebBaseURL is where the public consent and unsubscribe pages live (BROADCAST_WEB_BASE_URL);
	// defaults to PublicBaseURL. Set it when the admin web is served from another origin than the API.
	BroadcastWebBaseURL string
	// BroadcastTokenSecret signs the consent and unsubscribe links of crm.broadcast (BROADCAST_TOKEN_SECRET), a
	// secret of its own apart from SESSION_SECRET (review wave 8, M4). BroadcastTokenKeyID names it inside every
	// link (BROADCAST_TOKEN_KEY_ID, default "k1"). To rotate: set a new secret and a new id, and list the old pair
	// in BroadcastTokenOldKeys (BROADCAST_TOKEN_OLD_KEYS="id:secret,id:secret"); old links keep working for
	// stopping, never for agreeing. Dropping a pair revokes its links.
	BroadcastTokenSecret  string
	BroadcastTokenKeyID   string
	BroadcastTokenOldKeys map[string]string
	// WebhookSecret protects the signing secrets of outgoing webhooks at rest (WEBHOOK_SECRET), a secret of its own
	// apart from SESSION_SECRET (review wave 9, m5). WebhookSecretKeyID names it inside every sealed secret
	// (WEBHOOK_SECRET_KEY_ID, default "k1"); rotate like the broadcast keys: new secret and id, old pair in
	// WebhookSecretOldKeys (WEBHOOK_SECRET_OLD_KEYS="id:secret,id:secret"). Outside dev it is optional: without it
	// webhook endpoints cannot be created or rotated (webhooks_not_configured), API keys are unaffected.
	WebhookSecret        string
	WebhookSecretKeyID   string
	WebhookSecretOldKeys map[string]string
	// MarketplaceProvider is the marketplace adapter of the module sales.marketplace (MARKETPLACE_PROVIDER): "mock"
	// (the signed-webhook simulator, default in dev, refused in production) or "none". No real marketplace
	// partner exists; it needs a contract.
	MarketplaceProvider string
	// MarketplaceMockWebhookSecret signs the mock's webhooks (MARKETPLACE_MOCK_WEBHOOK_SECRET). Dev has a default.
	MarketplaceMockWebhookSecret string
	// ShippingProvider is the courier adapter of the module sales.storefront (SHIPPING_PROVIDER): "mock" (the example-rate
	// courier with a signed-webhook simulator, default in dev, refused in production) or "none". No real courier exists; it
	// needs a contract. ShippingMockWebhookSecret signs the mock's notifications (SHIPPING_MOCK_WEBHOOK_SECRET).
	ShippingProvider          string
	ShippingMockWebhookSecret string
	// PaymentMock2Enabled registers the second sandbox payment provider "mock2" (PAYMENT_MOCK2_ENABLED, PKG-03):
	// default on in dev, off elsewhere (staging needs PAYMENT_MOCK2_WEBHOOK_SECRET too), refused in production.
	PaymentMock2Enabled bool
	// PaymentMock2WebhookSecret signs mock2 webhooks (PAYMENT_MOCK2_WEBHOOK_SECRET). Dev has a default.
	PaymentMock2WebhookSecret string
	// PaymentIntentTTL is how long a QRIS intent can be paid (PAYMENT_INTENT_TTL, default 15m, assumed).
	PaymentIntentTTL time.Duration
	// PaymentOrphanAfter is how long captured QRIS money may stay unused by a sale before the admin
	// lists it as an orphan payment (PAYMENT_ORPHAN_AFTER, default 30m, assumed).
	PaymentOrphanAfter time.Duration
	// StorageDriver keeps uploaded files (STORAGE_DRIVER, PAR-01): "local" (a directory or Docker volume, default in
	// dev), "s3" (an S3-compatible bucket) or "none" (uploads off, default elsewhere). StorageLocalDir is the directory of
	// "local" (STORAGE_LOCAL_DIR; dev default .data/storage, which git ignores). StorageMaxBytes is the largest upload
	// (STORAGE_MAX_BYTES, default 2 MB). The S3 settings are S3_ENDPOINT, S3_REGION, S3_BUCKET, S3_ACCESS_KEY_ID and
	// S3_SECRET_ACCESS_KEY; the last one is a secret and never logged.
	StorageDriver   string
	StorageLocalDir string
	StorageMaxBytes int64
	// InvoiceAIProvider is the reader of the invoice scan of inventory.purchasing (INVOICE_AI_PROVIDER, PAR-22): "mock"
	// (a deterministic sample reader, default in dev, refused in production) or "none" (default elsewhere; uploads
	// answer 503). No real reader is implemented, so none of its API is described here.
	InvoiceAIProvider string
	S3Endpoint        string
	S3Region          string
	S3Bucket          string
	S3AccessKeyID     string
	S3SecretAccessKey string
}

// Payment providers (PAYMENT_PROVIDER).
const (
	PaymentProviderMock = "mock"
	PaymentProviderNone = "none"
	// PaymentProviderPiti: Piti by Layerbeat is the server default (needs PITI_API_KEY, CORE-38).
	PaymentProviderPiti = "piti"
)

// Payment defaults, assumed until a provider is chosen (docs/PROJECT.md, assumptions).
const (
	DefaultPaymentIntentTTL   = 15 * time.Minute
	DefaultPaymentOrphanAfter = 30 * time.Minute
	devMockWebhookSecret      = "dev-mock-webhook-secret-local-only"
	devMock2WebhookSecret     = "dev-mock2-webhook-secret-local-only"
)

// DefaultSyncFutureTolerance is assumed and confirmed in issue #77 (CORE-04).
const DefaultSyncFutureTolerance = 10 * time.Minute

// Account and plan limits, assumed (issue #19, confirmed by Arka as assumptions on 2026-12-09).
const (
	DefaultMaxBusinessesPerAccount = 10
	DefaultFreePlanMaxOutlets      = 1
)

// DefaultDeviceIdleAfter is assumed (issue #128): three days.
const DefaultDeviceIdleAfter = 3 * 24 * time.Hour

// Load reads and validates the configuration. All problems are reported together.
func Load(getenv func(string) string) (Config, error) {
	var errs []error
	get := func(key, def string) string {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return v
		}
		return def
	}

	c := Config{
		Env:           strings.ToLower(get("APP_ENV", EnvDev)),
		Port:          get("PORT", "8080"),
		PublicBaseURL: strings.TrimRight(get("PUBLIC_BASE_URL", "http://localhost:8080"), "/"),
		DatabaseURL:   get("DATABASE_URL", ""),
		SessionSecret: get("SESSION_SECRET", ""),
		LogLevel:      logx.ParseLevel(get("LOG_LEVEL", "info")),
		MigrationsDir: get("MIGRATIONS_DIR", ""),
	}

	switch c.Env {
	case EnvDev, EnvStaging, EnvProduction:
	default:
		errs = append(errs, fmt.Errorf("APP_ENV must be dev, staging or production, got %q", c.Env))
	}
	if n, err := strconv.Atoi(c.Port); err != nil || n < 1 || n > 65535 {
		errs = append(errs, fmt.Errorf("PORT must be a number from 1 to 65535, got %q", c.Port))
	}
	if u, err := url.Parse(c.PublicBaseURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		errs = append(errs, errors.New("PUBLIC_BASE_URL must be an http(s) URL"))
	}
	if c.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL is required"))
	}

	// Migrations default to on in dev and staging (docs/engineering/ci-cd-and-environments.md);
	// production applies them as an explicit release step unless MIGRATE_ON_START=true.
	migrateDefault := "false"
	if c.Env != EnvProduction {
		migrateDefault = "true"
	}
	if v, err := strconv.ParseBool(get("MIGRATE_ON_START", migrateDefault)); err != nil {
		errs = append(errs, errors.New("MIGRATE_ON_START must be true or false"))
	} else {
		c.MigrateOnStart = v
	}

	c.SyncFutureTolerance = DefaultSyncFutureTolerance
	if v := get("SYNC_FUTURE_TOLERANCE", ""); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 || d > 24*time.Hour {
			errs = append(errs, errors.New("SYNC_FUTURE_TOLERANCE must be a duration between 1s and 24h, for example 10m"))
		} else {
			c.SyncFutureTolerance = d
		}
	}

	c.DeviceIdleAfter = DefaultDeviceIdleAfter
	if v := get("DEVICE_IDLE_DAYS", ""); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 365 {
			errs = append(errs, errors.New("DEVICE_IDLE_DAYS must be a whole number of days from 1 to 365"))
		} else {
			c.DeviceIdleAfter = time.Duration(n) * 24 * time.Hour
		}
	}

	c.DeviceRoleLimit = 10
	if v := get("DEVICE_ROLE_LIMIT", ""); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 100 {
			errs = append(errs, errors.New("DEVICE_ROLE_LIMIT must be a whole number from 1 to 100"))
		} else {
			c.DeviceRoleLimit = n
		}
	}

	c.MaxBusinessesPerAccount = DefaultMaxBusinessesPerAccount
	if v := get("MAX_BUSINESSES_PER_ACCOUNT", ""); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 1000 {
			errs = append(errs, errors.New("MAX_BUSINESSES_PER_ACCOUNT must be a whole number from 1 to 1000"))
		} else {
			c.MaxBusinessesPerAccount = n
		}
	}
	c.FreePlanMaxOutlets = DefaultFreePlanMaxOutlets
	if v := get("FREE_PLAN_MAX_OUTLETS", ""); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 100 {
			errs = append(errs, errors.New("FREE_PLAN_MAX_OUTLETS must be a whole number from 1 to 100"))
		} else {
			c.FreePlanMaxOutlets = n
		}
	}

	c.MetricsToken = get("METRICS_TOKEN", "")
	if c.MetricsToken != "" && len(c.MetricsToken) < 16 {
		errs = append(errs, errors.New("METRICS_TOKEN must be at least 16 characters"))
	}

	if v := get("TRUSTED_PROXY_HOPS", ""); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 || n > 5 {
			errs = append(errs, errors.New("TRUSTED_PROXY_HOPS must be a whole number from 0 to 5"))
		} else {
			c.ProxyHops = n
		}
	}

	if v := get("CLIENT_IP_HEADER", ""); v != "" {
		if !validHeaderName(v) {
			errs = append(errs, errors.New("CLIENT_IP_HEADER must be an HTTP header name such as CF-Connecting-IP"))
		} else {
			c.ClientIPHeader = http.CanonicalHeaderKey(v)
		}
	}

	if c.Env == EnvDev && c.SessionSecret == "" {
		c.SessionSecret = devSessionSecret
	}
	if len(c.SessionSecret) < MinSessionSecretBytes {
		errs = append(errs, fmt.Errorf("SESSION_SECRET must be at least %d bytes", MinSessionSecretBytes))
	}
	if c.Env != EnvDev && c.SessionSecret == devSessionSecret {
		errs = append(errs, errors.New("SESSION_SECRET must not be the example value outside dev"))
	}

	// One-time codes: mock delivery only. Production refuses to start rather than silently run
	// without OTP or with a mock that prints codes.
	otpDefault := OTPModeLog
	if c.Env == EnvStaging {
		otpDefault = OTPModeFixed
	}
	c.OTPMode = strings.ToLower(get("OTP_MODE", otpDefault))
	c.OTPFixedCode = get("OTP_FIXED_CODE", "")
	if c.OTPMode == OTPModeFixed && c.OTPFixedCode == "" {
		if c.Env == EnvDev {
			c.OTPFixedCode = DefaultFixedOTP
		} else {
			errs = append(errs, errors.New("OTP_FIXED_CODE is required outside dev when OTP_MODE=fixed (set it in the environment, not in the repository)"))
		}
	}
	switch c.OTPMode {
	case OTPModeLog, OTPModeFixed:
	default:
		errs = append(errs, fmt.Errorf("OTP_MODE must be %s or %s, got %q", OTPModeLog, OTPModeFixed, c.OTPMode))
	}
	if c.OTPMode == OTPModeFixed && c.OTPFixedCode != "" {
		if len(c.OTPFixedCode) != 6 || strings.Trim(c.OTPFixedCode, "0123456789") != "" {
			errs = append(errs, errors.New("OTP_FIXED_CODE must be exactly six digits when OTP_MODE=fixed"))
		}
	} else if c.OTPMode != OTPModeFixed && c.OTPFixedCode != "" {
		errs = append(errs, errors.New("OTP_FIXED_CODE is only used with OTP_MODE=fixed"))
	}
	origins, err := httpx.ParseOrigins(get("CORS_ALLOWED_ORIGINS", ""))
	if err != nil {
		errs = append(errs, err)
	}
	c.CORSAllowedOrigins = origins

	// Payments (CORE-17): only the mock provider exists, so production runs without QRIS.
	// Default: mock in dev; in staging only when its secret is set; none in production.
	c.PaymentMockWebhookSecret = get("PAYMENT_MOCK_WEBHOOK_SECRET", "")
	payDefault := PaymentProviderNone
	if c.Env == EnvDev || (c.Env == EnvStaging && c.PaymentMockWebhookSecret != "") {
		payDefault = PaymentProviderMock
	}
	c.PaymentProvider = strings.ToLower(get("PAYMENT_PROVIDER", payDefault))
	switch c.PaymentProvider {
	case PaymentProviderNone:
	case PaymentProviderMock:
		if c.Env == EnvProduction {
			errs = append(errs, errors.New("PAYMENT_PROVIDER=mock is not allowed in production"))
		}
		if c.PaymentMockWebhookSecret == "" && c.Env == EnvDev {
			c.PaymentMockWebhookSecret = devMockWebhookSecret
		}
		if len(c.PaymentMockWebhookSecret) < 16 {
			errs = append(errs, errors.New("PAYMENT_MOCK_WEBHOOK_SECRET must be at least 16 bytes when PAYMENT_PROVIDER=mock (outside dev set it in the environment)"))
		} else if c.Env != EnvDev && c.PaymentMockWebhookSecret == devMockWebhookSecret {
			errs = append(errs, errors.New("PAYMENT_MOCK_WEBHOOK_SECRET must not be the dev default outside dev"))
		}
	case PaymentProviderPiti:
		// Credentials are checked with the rest of the Piti settings below.
	default:
		errs = append(errs, fmt.Errorf("PAYMENT_PROVIDER must be %s, %s or %s, got %q", PaymentProviderMock, PaymentProviderPiti, PaymentProviderNone, c.PaymentProvider))
	}
	c.Payments = loadPayments(get, c.Env, c.PaymentProvider == PaymentProviderPiti, &errs)
	// The second payment sandbox provider (PKG-03): same rule as the first mock, but never the default provider.
	c.PaymentMock2WebhookSecret = get("PAYMENT_MOCK2_WEBHOOK_SECRET", "")
	if v, err := strconv.ParseBool(get("PAYMENT_MOCK2_ENABLED", strconv.FormatBool(c.Env == EnvDev))); err != nil {
		errs = append(errs, fmt.Errorf("PAYMENT_MOCK2_ENABLED must be true or false: %w", err))
	} else {
		c.PaymentMock2Enabled = v
	}
	if c.PaymentMock2Enabled {
		if c.Env == EnvProduction {
			errs = append(errs, errors.New("PAYMENT_MOCK2_ENABLED is not allowed in production"))
		}
		if c.PaymentMock2WebhookSecret == "" && c.Env == EnvDev {
			c.PaymentMock2WebhookSecret = devMock2WebhookSecret
		}
		if len(c.PaymentMock2WebhookSecret) < 16 {
			errs = append(errs, errors.New("PAYMENT_MOCK2_WEBHOOK_SECRET must be at least 16 bytes when PAYMENT_MOCK2_ENABLED=true (outside dev set it in the environment)"))
		} else if c.Env != EnvDev && c.PaymentMock2WebhookSecret == devMock2WebhookSecret {
			errs = append(errs, errors.New("PAYMENT_MOCK2_WEBHOOK_SECRET must not be the dev default outside dev"))
		}
	}
	// Billing: the same rule as the payment mock (mock in dev, in staging only with a secret, never in production).
	c.BillingMockWebhookSecret = get("BILLING_MOCK_WEBHOOK_SECRET", "")
	if v, err := strconv.ParseBool(get("BILLING_ENFORCE", "false")); err != nil {
		errs = append(errs, fmt.Errorf("BILLING_ENFORCE must be true or false: %w", err))
	} else {
		c.BillingEnforce = v
	}
	billDefault := PaymentProviderNone
	if c.Env == EnvDev || (c.Env == EnvStaging && c.BillingMockWebhookSecret != "") {
		billDefault = PaymentProviderMock
	}
	c.BillingProvider = strings.ToLower(get("BILLING_PROVIDER", billDefault))
	switch c.BillingProvider {
	case PaymentProviderNone:
	case PaymentProviderMock:
		if c.Env == EnvProduction {
			errs = append(errs, errors.New("BILLING_PROVIDER=mock is not allowed in production"))
		}
		if c.BillingMockWebhookSecret == "" && c.Env == EnvDev {
			c.BillingMockWebhookSecret = devMockWebhookSecret
		}
		if len(c.BillingMockWebhookSecret) < 16 {
			errs = append(errs, errors.New("BILLING_MOCK_WEBHOOK_SECRET must be at least 16 bytes when BILLING_PROVIDER=mock (outside dev set it in the environment)"))
		} else if c.Env != EnvDev && c.BillingMockWebhookSecret == devMockWebhookSecret {
			errs = append(errs, errors.New("BILLING_MOCK_WEBHOOK_SECRET must not be the dev default outside dev"))
		}
	default:
		errs = append(errs, fmt.Errorf("BILLING_PROVIDER must be %s or %s, got %q", PaymentProviderMock, PaymentProviderNone, c.BillingProvider))
	}
	// Online orders (MOD-06): same rule as the payment mock. The mock is dev-only unless staging sets a secret.
	c.OnlineOrdersMockWebhookSecret = get("ONLINE_ORDERS_MOCK_WEBHOOK_SECRET", "")
	onlineDefault := PaymentProviderNone
	if c.Env == EnvDev || (c.Env == EnvStaging && c.OnlineOrdersMockWebhookSecret != "") {
		onlineDefault = PaymentProviderMock
	}
	c.OnlineOrdersProvider = strings.ToLower(get("ONLINE_ORDERS_PROVIDER", onlineDefault))
	switch c.OnlineOrdersProvider {
	case PaymentProviderNone:
	case PaymentProviderMock:
		if c.Env == EnvProduction {
			errs = append(errs, errors.New("ONLINE_ORDERS_PROVIDER=mock is not allowed in production"))
		}
		if c.OnlineOrdersMockWebhookSecret == "" && c.Env == EnvDev {
			c.OnlineOrdersMockWebhookSecret = devMockWebhookSecret
		}
		if len(c.OnlineOrdersMockWebhookSecret) < 16 {
			errs = append(errs, errors.New("ONLINE_ORDERS_MOCK_WEBHOOK_SECRET must be at least 16 bytes when ONLINE_ORDERS_PROVIDER=mock (outside dev set it in the environment)"))
		} else if c.Env != EnvDev && c.OnlineOrdersMockWebhookSecret == devMockWebhookSecret {
			errs = append(errs, errors.New("ONLINE_ORDERS_MOCK_WEBHOOK_SECRET must not be the dev default outside dev"))
		}
	default:
		errs = append(errs, fmt.Errorf("ONLINE_ORDERS_PROVIDER must be %s or %s, got %q", PaymentProviderMock, PaymentProviderNone, c.OnlineOrdersProvider))
	}
	// External accounting (PAR-21): same rule as the other mocks.
	c.AccountingSyncMockWebhookSecret = get("ACCOUNTING_SYNC_MOCK_WEBHOOK_SECRET", "")
	accountingSyncDefault := PaymentProviderNone
	if c.Env == EnvDev || (c.Env == EnvStaging && c.AccountingSyncMockWebhookSecret != "") {
		accountingSyncDefault = PaymentProviderMock
	}
	c.AccountingSyncProvider = strings.ToLower(get("ACCOUNTING_SYNC_PROVIDER", accountingSyncDefault))
	switch c.AccountingSyncProvider {
	case PaymentProviderNone:
	case PaymentProviderMock:
		if c.Env == EnvProduction {
			errs = append(errs, errors.New("ACCOUNTING_SYNC_PROVIDER=mock is not allowed in production"))
		}
		if c.AccountingSyncMockWebhookSecret == "" && c.Env == EnvDev {
			c.AccountingSyncMockWebhookSecret = devMockWebhookSecret
		}
		if len(c.AccountingSyncMockWebhookSecret) < 16 {
			errs = append(errs, errors.New("ACCOUNTING_SYNC_MOCK_WEBHOOK_SECRET must be at least 16 bytes when ACCOUNTING_SYNC_PROVIDER=mock (outside dev set it in the environment)"))
		} else if c.Env != EnvDev && c.AccountingSyncMockWebhookSecret == devMockWebhookSecret {
			errs = append(errs, errors.New("ACCOUNTING_SYNC_MOCK_WEBHOOK_SECRET must not be the dev default outside dev"))
		}
	default:
		errs = append(errs, fmt.Errorf("ACCOUNTING_SYNC_PROVIDER must be %s or %s, got %q", PaymentProviderMock, PaymentProviderNone, c.AccountingSyncProvider))
	}
	c.AccountingSyncSecret = get("ACCOUNTING_SYNC_SECRET", "")
	c.AccountingSyncSecretKeyID = get("ACCOUNTING_SYNC_SECRET_KEY_ID", "k1")
	if c.AccountingSyncSecret == "" && c.Env == EnvDev {
		c.AccountingSyncSecret = devAccountingSyncSecret
	}
	switch {
	case c.AccountingSyncSecret == "":
	case len(c.AccountingSyncSecret) < MinSessionSecretBytes:
		errs = append(errs, fmt.Errorf("ACCOUNTING_SYNC_SECRET must be at least %d bytes (a secret of its own, not SESSION_SECRET)", MinSessionSecretBytes))
	case c.Env != EnvDev && c.AccountingSyncSecret == devAccountingSyncSecret:
		errs = append(errs, errors.New("ACCOUNTING_SYNC_SECRET must not be the dev default outside dev"))
	case c.AccountingSyncSecret == c.SessionSecret:
		errs = append(errs, errors.New("ACCOUNTING_SYNC_SECRET must differ from SESSION_SECRET"))
	}
	// Broadcast (MOD-10): same rule as the other mocks. The mock is dev-only unless staging sets a secret.
	c.BroadcastMockWebhookSecret = get("BROADCAST_MOCK_WEBHOOK_SECRET", "")
	broadcastDefault := PaymentProviderNone
	if c.Env == EnvDev || (c.Env == EnvStaging && c.BroadcastMockWebhookSecret != "") {
		broadcastDefault = PaymentProviderMock
	}
	c.BroadcastProvider = strings.ToLower(get("BROADCAST_PROVIDER", broadcastDefault))
	switch c.BroadcastProvider {
	case PaymentProviderNone:
	case PaymentProviderMock:
		if c.Env == EnvProduction {
			errs = append(errs, errors.New("BROADCAST_PROVIDER=mock is not allowed in production"))
		}
		if c.BroadcastMockWebhookSecret == "" && c.Env == EnvDev {
			c.BroadcastMockWebhookSecret = devMockWebhookSecret
		}
		if len(c.BroadcastMockWebhookSecret) < 16 {
			errs = append(errs, errors.New("BROADCAST_MOCK_WEBHOOK_SECRET must be at least 16 bytes when BROADCAST_PROVIDER=mock (outside dev set it in the environment)"))
		} else if c.Env != EnvDev && c.BroadcastMockWebhookSecret == devMockWebhookSecret {
			errs = append(errs, errors.New("BROADCAST_MOCK_WEBHOOK_SECRET must not be the dev default outside dev"))
		}
	default:
		errs = append(errs, fmt.Errorf("BROADCAST_PROVIDER must be %s or %s, got %q", PaymentProviderMock, PaymentProviderNone, c.BroadcastProvider))
	}
	c.BroadcastWebBaseURL = strings.TrimRight(get("BROADCAST_WEB_BASE_URL", c.PublicBaseURL), "/")
	if u, err := url.Parse(c.BroadcastWebBaseURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		errs = append(errs, fmt.Errorf("BROADCAST_WEB_BASE_URL must be an http(s) URL, got %q", c.BroadcastWebBaseURL))
	}
	// Broadcast link keys: a secret of its own, never SESSION_SECRET. Dev has a default. Elsewhere it is required as
	// soon as the module is configured (a provider, a web base URL or the secret itself); with none of those the
	// module stays unconfigured and refuses to make links or send (broadcast_not_configured), so a deployment
	// that does not use crm.broadcast needs nothing.
	c.BroadcastTokenSecret = get("BROADCAST_TOKEN_SECRET", "")
	c.BroadcastTokenKeyID = get("BROADCAST_TOKEN_KEY_ID", "k1")
	if c.BroadcastTokenSecret == "" && c.Env == EnvDev {
		c.BroadcastTokenSecret = devBroadcastTokenSecret
	}
	broadcastConfigured := c.BroadcastTokenSecret != "" || c.BroadcastProvider != PaymentProviderNone || get("BROADCAST_WEB_BASE_URL", "") != ""
	switch {
	case !broadcastConfigured:
	case len(c.BroadcastTokenSecret) < MinSessionSecretBytes:
		errs = append(errs, fmt.Errorf("BROADCAST_TOKEN_SECRET must be at least %d bytes (a secret of its own, not SESSION_SECRET)", MinSessionSecretBytes))
	case c.Env != EnvDev && c.BroadcastTokenSecret == devBroadcastTokenSecret:
		errs = append(errs, errors.New("BROADCAST_TOKEN_SECRET must not be the dev default outside dev"))
	case c.BroadcastTokenSecret == c.SessionSecret:
		errs = append(errs, errors.New("BROADCAST_TOKEN_SECRET must differ from SESSION_SECRET"))
	}
	c.BroadcastTokenOldKeys = map[string]string{}
	for _, pair := range strings.Split(get("BROADCAST_TOKEN_OLD_KEYS", ""), ",") {
		if pair = strings.TrimSpace(pair); pair == "" {
			continue
		}
		id, secret, ok := strings.Cut(pair, ":")
		if !ok || id == "" || len(secret) < MinSessionSecretBytes {
			errs = append(errs, fmt.Errorf("BROADCAST_TOKEN_OLD_KEYS entries are id:secret with a secret of at least %d bytes", MinSessionSecretBytes))
			continue
		}
		if _, dup := c.BroadcastTokenOldKeys[id]; dup || id == c.BroadcastTokenKeyID {
			errs = append(errs, fmt.Errorf("BROADCAST_TOKEN_OLD_KEYS id %q repeats another key id", id))
			continue
		}
		c.BroadcastTokenOldKeys[id] = secret
	}
	// Webhook secret key (docs/specs/public-api.md): a key of its own, never SESSION_SECRET. Dev has a default.
	c.WebhookSecret = get("WEBHOOK_SECRET", "")
	c.WebhookSecretKeyID = get("WEBHOOK_SECRET_KEY_ID", "k1")
	if c.WebhookSecret == "" && c.Env == EnvDev {
		c.WebhookSecret = devWebhookSecret
	}
	switch {
	case c.WebhookSecret == "":
	case len(c.WebhookSecret) < MinSessionSecretBytes:
		errs = append(errs, fmt.Errorf("WEBHOOK_SECRET must be at least %d bytes (a secret of its own, not SESSION_SECRET)", MinSessionSecretBytes))
	case c.Env != EnvDev && c.WebhookSecret == devWebhookSecret:
		errs = append(errs, errors.New("WEBHOOK_SECRET must not be the dev default outside dev"))
	case c.WebhookSecret == c.SessionSecret:
		errs = append(errs, errors.New("WEBHOOK_SECRET must differ from SESSION_SECRET"))
	}
	c.WebhookSecretOldKeys = map[string]string{}
	for _, pair := range strings.Split(get("WEBHOOK_SECRET_OLD_KEYS", ""), ",") {
		if pair = strings.TrimSpace(pair); pair == "" {
			continue
		}
		id, secret, ok := strings.Cut(pair, ":")
		if !ok || id == "" || len(id) > 32 || len(secret) < MinSessionSecretBytes {
			errs = append(errs, fmt.Errorf("WEBHOOK_SECRET_OLD_KEYS entries are id:secret with a secret of at least %d bytes", MinSessionSecretBytes))
			continue
		}
		if _, dup := c.WebhookSecretOldKeys[id]; dup || id == c.WebhookSecretKeyID {
			errs = append(errs, fmt.Errorf("WEBHOOK_SECRET_OLD_KEYS id %q repeats another key id", id))
			continue
		}
		c.WebhookSecretOldKeys[id] = secret
	}
	// Marketplace (MOD-11): same rule as the other mocks.
	c.MarketplaceMockWebhookSecret = get("MARKETPLACE_MOCK_WEBHOOK_SECRET", "")
	marketplaceDefault := PaymentProviderNone
	if c.Env == EnvDev || (c.Env == EnvStaging && c.MarketplaceMockWebhookSecret != "") {
		marketplaceDefault = PaymentProviderMock
	}
	c.MarketplaceProvider = strings.ToLower(get("MARKETPLACE_PROVIDER", marketplaceDefault))
	switch c.MarketplaceProvider {
	case PaymentProviderNone:
	case PaymentProviderMock:
		if c.Env == EnvProduction {
			errs = append(errs, errors.New("MARKETPLACE_PROVIDER=mock is not allowed in production"))
		}
		if c.MarketplaceMockWebhookSecret == "" && c.Env == EnvDev {
			c.MarketplaceMockWebhookSecret = devMockWebhookSecret
		}
		if len(c.MarketplaceMockWebhookSecret) < 16 {
			errs = append(errs, errors.New("MARKETPLACE_MOCK_WEBHOOK_SECRET must be at least 16 bytes when MARKETPLACE_PROVIDER=mock (outside dev set it in the environment)"))
		} else if c.Env != EnvDev && c.MarketplaceMockWebhookSecret == devMockWebhookSecret {
			errs = append(errs, errors.New("MARKETPLACE_MOCK_WEBHOOK_SECRET must not be the dev default outside dev"))
		}
	default:
		errs = append(errs, fmt.Errorf("MARKETPLACE_PROVIDER must be %s or %s, got %q", PaymentProviderMock, PaymentProviderNone, c.MarketplaceProvider))
	}
	// Courier of the online shop (PAR-18): same rule as the other mocks.
	c.ShippingMockWebhookSecret = get("SHIPPING_MOCK_WEBHOOK_SECRET", "")
	shippingDefault := PaymentProviderNone
	if c.Env == EnvDev || (c.Env == EnvStaging && c.ShippingMockWebhookSecret != "") {
		shippingDefault = PaymentProviderMock
	}
	c.ShippingProvider = strings.ToLower(get("SHIPPING_PROVIDER", shippingDefault))
	switch c.ShippingProvider {
	case PaymentProviderNone:
	case PaymentProviderMock:
		if c.Env == EnvProduction {
			errs = append(errs, errors.New("SHIPPING_PROVIDER=mock is not allowed in production"))
		}
		if c.ShippingMockWebhookSecret == "" && c.Env == EnvDev {
			c.ShippingMockWebhookSecret = devMockWebhookSecret
		}
		if len(c.ShippingMockWebhookSecret) < 16 {
			errs = append(errs, errors.New("SHIPPING_MOCK_WEBHOOK_SECRET must be at least 16 bytes when SHIPPING_PROVIDER=mock (outside dev set it in the environment)"))
		} else if c.Env != EnvDev && c.ShippingMockWebhookSecret == devMockWebhookSecret {
			errs = append(errs, errors.New("SHIPPING_MOCK_WEBHOOK_SECRET must not be the dev default outside dev"))
		}
	default:
		errs = append(errs, fmt.Errorf("SHIPPING_PROVIDER must be %s or %s, got %q", PaymentProviderMock, PaymentProviderNone, c.ShippingProvider))
	}
	c.PaymentIntentTTL, c.PaymentOrphanAfter = DefaultPaymentIntentTTL, DefaultPaymentOrphanAfter
	for _, d := range []struct {
		key string
		dst *time.Duration
	}{{"PAYMENT_INTENT_TTL", &c.PaymentIntentTTL}, {"PAYMENT_ORPHAN_AFTER", &c.PaymentOrphanAfter}} {
		if v := get(d.key, ""); v != "" {
			if x, err := time.ParseDuration(v); err != nil || x < time.Minute || x > 24*time.Hour {
				errs = append(errs, fmt.Errorf("%s must be a duration between 1m and 24h, got %q", d.key, v))
			} else {
				*d.dst = x
			}
		}
	}

	if c.Env == EnvProduction {
		errs = append(errs, errors.New("production needs a real OTP provider, and none is implemented yet: only dev and staging can start (mock OTP)"))
	}

	// Invoice reader (PAR-22): the mock calls nothing outside the process, so it needs no secret.
	invoiceDefault := PaymentProviderNone
	if c.Env == EnvDev {
		invoiceDefault = PaymentProviderMock
	}
	c.InvoiceAIProvider = strings.ToLower(get("INVOICE_AI_PROVIDER", invoiceDefault))
	switch c.InvoiceAIProvider {
	case PaymentProviderNone:
	case PaymentProviderMock:
		if c.Env == EnvProduction {
			errs = append(errs, errors.New("INVOICE_AI_PROVIDER=mock is not allowed in production"))
		}
	default:
		errs = append(errs, fmt.Errorf("INVOICE_AI_PROVIDER must be %s or %s, got %q", PaymentProviderMock, PaymentProviderNone, c.InvoiceAIProvider))
	}

	// Uploaded files (PAR-01). Local under a git-ignored directory in dev; elsewhere off until chosen.
	storageDefault, localDirDefault := "none", ""
	if c.Env == EnvDev {
		storageDefault, localDirDefault = "local", ".data/storage"
	}
	c.StorageDriver = strings.ToLower(get("STORAGE_DRIVER", storageDefault))
	c.StorageLocalDir = get("STORAGE_LOCAL_DIR", localDirDefault)
	c.StorageMaxBytes = 2 << 20
	if v := get("STORAGE_MAX_BYTES", ""); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 1024 || n > 20<<20 {
			errs = append(errs, errors.New("STORAGE_MAX_BYTES must be a whole number of bytes from 1024 to 20971520"))
		} else {
			c.StorageMaxBytes = n
		}
	}
	switch c.StorageDriver {
	case "none":
	case "local":
		if c.StorageLocalDir == "" {
			errs = append(errs, errors.New("STORAGE_LOCAL_DIR is required when STORAGE_DRIVER=local"))
		}
	case "s3":
		c.S3Endpoint, c.S3Region, c.S3Bucket = get("S3_ENDPOINT", ""), get("S3_REGION", ""), get("S3_BUCKET", "")
		c.S3AccessKeyID, c.S3SecretAccessKey = get("S3_ACCESS_KEY_ID", ""), get("S3_SECRET_ACCESS_KEY", "")
		if c.S3Endpoint == "" || c.S3Region == "" || c.S3Bucket == "" || c.S3AccessKeyID == "" || c.S3SecretAccessKey == "" {
			errs = append(errs, errors.New("S3_ENDPOINT, S3_REGION, S3_BUCKET, S3_ACCESS_KEY_ID and S3_SECRET_ACCESS_KEY are required when STORAGE_DRIVER=s3"))
		}
	default:
		errs = append(errs, fmt.Errorf("STORAGE_DRIVER must be local, s3 or none, got %q", c.StorageDriver))
	}

	return c, errors.Join(errs...)
}

// LogValue keeps secrets out of logs even when the whole struct is logged.
func (c Config) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("env", c.Env),
		slog.String("port", c.Port),
		slog.String("public_base_url", c.PublicBaseURL),
		slog.Bool("migrate_on_start", c.MigrateOnStart),
		slog.String("otp_mode", c.OTPMode),
		slog.Int("cors_origins", len(c.CORSAllowedOrigins)),
		slog.Duration("sync_future_tolerance", c.SyncFutureTolerance),
		slog.Int("proxy_hops", c.ProxyHops),
		slog.Int("max_businesses_per_account", c.MaxBusinessesPerAccount),
		slog.Int("free_plan_max_outlets", c.FreePlanMaxOutlets),
		slog.String("client_ip_header", c.ClientIPHeader),
		slog.String("payment_provider", c.PaymentProvider),
		slog.String("billing_provider", c.BillingProvider),
		slog.Bool("billing_enforce", c.BillingEnforce),
		slog.String("online_orders_provider", c.OnlineOrdersProvider),
		slog.String("broadcast_provider", c.BroadcastProvider),
		slog.String("marketplace_provider", c.MarketplaceProvider),
		slog.String("shipping_provider", c.ShippingProvider),
		slog.String("storage_driver", c.StorageDriver),
		slog.String("invoice_ai_provider", c.InvoiceAIProvider),
		slog.Duration("payment_intent_ttl", c.PaymentIntentTTL),
		slog.Duration("payment_orphan_after", c.PaymentOrphanAfter),
		slog.String("log_level", strings.ToLower(c.LogLevel.String())),
	)
}

// validHeaderName accepts letters, digits and hyphens: enough for the proxy headers in use.
func validHeaderName(s string) bool {
	for _, r := range s {
		if !(r == '-' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			return false
		}
	}
	return s != ""
}

package main

import (
	"log/slog"
	"net"
	"net/http"
	"time"

	"pos/api/internal/core/payments"
	"pos/api/internal/core/payments/provider"
	"pos/api/internal/core/payments/provider/pitifake"
	"pos/api/internal/platform/config"
)

// registerPiti adds Piti by Layerbeat to the payment registry (CORE-38, ADR-0023):
//   - "piti" (the platform key, businesses are sub-merchants) only when PITI_API_KEY is set; it becomes the server
//     default when PAYMENT_PROVIDER=piti, otherwise it is reachable through routes.
//   - "piti_own" (a business's own keys) when the server can store them (PAYMENT_PITI_OWN_ENABLED + master key).
//
// With PITI_FAKE=true (dev only) the base URL points at an in-process fake of the Piti API on a loopback port, so
// the till and the e2e tests run without a real key; the dev simulator signs the Piti-shaped notifications.
func registerPiti(cfg config.Config, opt *payments.IntentOptions, log *slog.Logger) {
	pc := cfg.Payments
	opt.Production = cfg.Env == config.EnvProduction
	opt.SkipWebhookCheck = pc.PitiFake
	base := pc.PitiBaseURL
	if pc.PitiFake {
		if u, err := startPitiFake(log); err != nil {
			log.Error("PITI_FAKE: cannot start the fake Piti server", "err", err)
		} else {
			base = u
		}
		opt.Simulator = true
	}
	if pc.PitiConfigured() {
		piti := provider.NewPiti(provider.PitiConfig{Code: provider.PitiCode, BaseURL: base, APIKey: pc.PitiAPIKey, WebhookSecret: pc.PitiWebhookSecret})
		if cfg.PaymentProvider == config.PaymentProviderPiti {
			opt.Provider = piti
		} else {
			opt.Providers = append(opt.Providers, piti)
		}
	}
	if pc.PitiOwnEnabled && pc.CredentialsKeys.Enabled() {
		opt.Providers = append(opt.Providers, provider.NewPiti(provider.PitiConfig{Code: provider.PitiOwnCode, BaseURL: base}))
	}
}

// startPitiFake serves the fake Piti API on 127.0.0.1 (a random port) that accepts any bearer key (the platform key and a business's own test key alike) until the process ends.
func startPitiFake(log *slog.Logger) (string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	srv := &http.Server{Handler: pitifake.New("").Handler(), ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	url := "http://" + ln.Addr().String()
	log.Info("PITI_FAKE: fake Piti API for development", "url", url)
	return url, nil
}

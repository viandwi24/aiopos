package main

import (
	"context"
	"fmt"
	"log/slog"

	"pos/api/internal/core/integrations"
	"pos/api/internal/platform/config"
	"pos/api/internal/platform/jobs"
	"pos/api/internal/platform/tenant"
)

// newIntegrations builds the service of API keys and webhooks (docs/specs/public-api.md), subscribes it to the
// outbox (core subscription, always on) and adds the delivery job. Webhook secrets are encrypted with a key of
// their own (WEBHOOK_SECRET, WEBHOOK_SECRET_KEY_ID, WEBHOOK_SECRET_OLD_KEYS), never SESSION_SECRET. http to
// localhost is allowed in dev only.
func newIntegrations(run *tenant.Runner, found *foundation, cfg config.Config, log *slog.Logger) (*integrations.Service, error) {
	oldKeys := map[string][]byte{}
	for id, k := range cfg.WebhookSecretOldKeys {
		oldKeys[id] = []byte(k)
	}
	svc, err := integrations.New(run, integrations.Options{
		SecretKey:   []byte(cfg.WebhookSecret),
		SecretKeyID: cfg.WebhookSecretKeyID,
		OldKeys:     oldKeys,
		AllowLocal:  cfg.Env == config.EnvDev,
		Log:         log,
	})
	if err != nil {
		return nil, fmt.Errorf("integrations: %w", err)
	}
	if err := found.Bus.Subscribe(svc.Subscription()); err != nil {
		return nil, fmt.Errorf("integrations subscription: %w", err)
	}
	if err := found.Jobs.Add(jobs.Job{
		Name:    integrations.WorkerJob,
		Every:   integrations.WorkerEvery,
		Timeout: integrations.WorkerTimeout,
		Run: func(ctx context.Context) error {
			n, err := svc.RunWorker(ctx)
			if n > 0 {
				log.Info("webhooks attempted", "deliveries", n)
			}
			return err
		},
	}); err != nil {
		return nil, fmt.Errorf("jobs: %w", err)
	}
	return svc, nil
}

package main

import (
	"context"
	"fmt"
	"log/slog"

	platformapi "pos/api/internal/core/platform/api"
	"pos/api/internal/modules/broadcast"
	"pos/api/internal/modules/broadcast/provider"
	"pos/api/internal/platform/config"
	"pos/api/internal/platform/jobs"
	"pos/api/internal/platform/tenant"
)

// newBroadcastService builds the service of the module crm.broadcast (MOD-10). The provider is the signed-webhook
// mock only when BROADCAST_PROVIDER=mock (docs/specs/modules/crm-broadcast.md); otherwise only the manual wa.me
// mode works. The consent links are signed with BROADCAST_TOKEN_SECRET (a key id inside each link, retired ids still
// honoured for stopping), never with SESSION_SECRET.
func newBroadcastService(run *tenant.Runner, switches platformapi.Modules, cfg config.Config) (*broadcast.Service, error) {
	if cfg.BroadcastTokenSecret == "" { // not configured: the module answers broadcast_not_configured, nothing else
		return broadcast.NewService(run, switches, broadcast.Options{WebBaseURL: cfg.BroadcastWebBaseURL}), nil
	}
	retired := map[string][]byte{}
	for id, secret := range cfg.BroadcastTokenOldKeys {
		retired[id] = []byte(secret)
	}
	keys, err := broadcast.NewKeyRing(cfg.BroadcastTokenKeyID, []byte(cfg.BroadcastTokenSecret), retired)
	if err != nil {
		return nil, fmt.Errorf("broadcast link keys: %w", err)
	}
	opt := broadcast.Options{LinkKeys: keys, WebBaseURL: cfg.BroadcastWebBaseURL}
	if cfg.BroadcastProvider == config.PaymentProviderMock {
		opt.Provider = provider.Mock{Secret: []byte(cfg.BroadcastMockWebhookSecret)}
	}
	return broadcast.NewService(run, switches, opt), nil
}

// registerBroadcastJob adds the job that makes the recipients of due scheduled campaigns and sends in mock mode.
func registerBroadcastJob(runner *jobs.Runner, svc *broadcast.Service, log *slog.Logger) error {
	if err := runner.Add(jobs.Job{
		Name:  broadcast.WorkerJob,
		Every: broadcast.WorkerEvery,
		Run: func(ctx context.Context) error {
			n, err := svc.RunWorker(ctx)
			if n > 0 {
				log.Info("broadcast sent", "messages", n)
			}
			return err
		},
	}); err != nil {
		return fmt.Errorf("jobs: %w", err)
	}
	return nil
}

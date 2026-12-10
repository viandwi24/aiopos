package main

import (
	"context"
	"fmt"
	"log/slog"

	platform "pos/api/internal/core/platform"
	platformapi "pos/api/internal/core/platform/api"
	"pos/api/internal/core/stock"
	"pos/api/internal/modules/marketplace"
	"pos/api/internal/modules/marketplace/provider"
	"pos/api/internal/platform/config"
	"pos/api/internal/platform/jobs"
	"pos/api/internal/platform/tenant"
)

// newMarketplaceService builds the service of the module sales.marketplace (MOD-11). The provider is the
// signed-webhook mock only when MARKETPLACE_PROVIDER=mock (docs/specs/modules/sales-marketplace.md); otherwise
// no push is sent and the webhook is off. Stock movements of marketplace orders go through core/stock's public API.
func newMarketplaceService(run *tenant.Runner, switches platformapi.Modules, cfg config.Config) *marketplace.Service {
	opt := marketplace.Options{}
	if cfg.MarketplaceProvider == config.PaymentProviderMock {
		opt.Provider = provider.NewMock([]byte(cfg.MarketplaceMockWebhookSecret))
	}
	return marketplace.NewService(run, switches, platform.Business{}, stock.Marketplace{}, opt)
}

// registerMarketplaceJob adds the job that sends the queued stock pushes.
func registerMarketplaceJob(runner *jobs.Runner, svc *marketplace.Service, log *slog.Logger) error {
	if err := runner.Add(jobs.Job{
		Name:  marketplace.WorkerJob,
		Every: marketplace.WorkerEvery,
		Run: func(ctx context.Context) error {
			n, err := svc.RunWorker(ctx)
			if n > 0 {
				log.Info("marketplace stock pushed", "listings", n)
			}
			return err
		},
	}); err != nil {
		return fmt.Errorf("jobs: %w", err)
	}
	return nil
}

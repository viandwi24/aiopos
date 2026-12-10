package main

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	paymentsapi "pos/api/internal/core/payments/api"
	platform "pos/api/internal/core/platform"
	platformapi "pos/api/internal/core/platform/api"
	coresync "pos/api/internal/core/sync"
	"pos/api/internal/modules/bundles"
	"pos/api/internal/modules/storefront"
	storefrontapi "pos/api/internal/modules/storefront/api"
	"pos/api/internal/modules/storefront/provider"
	"pos/api/internal/platform/config"
	"pos/api/internal/platform/jobs"
	"pos/api/internal/platform/tenant"
)

// registerStorefrontSync lets devices pull confirmed online orders and push the link of an order to the bill the cashier made
// (PAR-18). The entity is served to every device; whether the module is on decides what the app shows, and the mutation is
// refused while it is off.
func registerStorefrontSync(s *coresync.Service, switches platformapi.Modules) {
	s.RegisterEntity(storefrontapi.EntityOrder, storefront.OrderReader())
	s.Register(storefrontapi.MutationLink, storefront.LinkHandler(switches))
}

// newStorefrontService builds the service of the module sales.storefront. The courier is the example-rate mock only when
// SHIPPING_PROVIDER=mock (docs/specs/modules/sales-storefront.md); otherwise courier delivery is off.
func newStorefrontService(run *tenant.Runner, switches platformapi.Modules, cfg config.Config, charges paymentsapi.GuestCharges, intents paymentsapi.Intents) *storefront.Service {
	opts := []storefront.Option{storefront.WithPayments(charges, intents, platform.NewSettings(run)), storefront.WithBundles(bundles.ComponentsAt)}
	if cfg.ShippingProvider == config.PaymentProviderMock {
		opts = append(opts, storefront.WithCourier(provider.NewMock([]byte(cfg.ShippingMockWebhookSecret))))
	}
	return storefront.NewService(run, switches, time.Now, opts...)
}

// registerStorefrontJob adds the job that blanks the personal data of buyers 90 days after their order ended.
func registerStorefrontJob(runner *jobs.Runner, svc *storefront.Service, log *slog.Logger) error {
	if err := runner.Add(jobs.Job{
		Name:  storefront.RetentionJob,
		Every: storefront.RetentionEvery,
		Run: func(ctx context.Context) error {
			n, err := svc.Anonymize(ctx, log)
			if n > 0 {
				log.Info("storefront buyers anonymized", "buyers", n)
			}
			return err
		},
	}); err != nil {
		return fmt.Errorf("jobs: %w", err)
	}
	if err := runner.Add(jobs.Job{Name: storefront.ExpireJob, Every: storefront.ExpireEvery, Run: svc.ExpireAll}); err != nil {
		return fmt.Errorf("jobs: %w", err)
	}
	return nil
}

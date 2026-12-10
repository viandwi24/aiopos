package main

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	platformapi "pos/api/internal/core/platform/api"
	"pos/api/internal/modules/accounting"
	"pos/api/internal/modules/accounting/accountingsync"
	"pos/api/internal/platform/config"
	"pos/api/internal/platform/jobs"
	"pos/api/internal/platform/tenant"
)

// newAccountingService builds the service of the module finance.accounting with its external connection
// (PAR-21): the sandbox provider only when ACCOUNTING_SYNC_PROVIDER=mock, none otherwise. The provider keys of the
// connections are sealed with ACCOUNTING_SYNC_SECRET, a key of its own.
func newAccountingService(run *tenant.Runner, switches platformapi.Modules, cfg config.Config) (*accounting.Service, error) {
	opt := accounting.SyncOptions{Secret: []byte(cfg.AccountingSyncSecret), KeyID: cfg.AccountingSyncSecretKeyID}
	if cfg.AccountingSyncProvider == config.PaymentProviderMock {
		opt.Provider = accountingsync.Mock{Secret: []byte(cfg.AccountingSyncMockWebhookSecret)}
	}
	svc, err := accounting.NewService(run, switches, time.Now).WithSync(opt)
	if err != nil {
		return nil, fmt.Errorf("accounting sync: %w", err)
	}
	return svc, nil
}

// registerAccountingSyncJob adds the job that pushes the journal entries of connected businesses.
func registerAccountingSyncJob(runner *jobs.Runner, svc *accounting.Service, log *slog.Logger) error {
	if err := runner.Add(jobs.Job{
		Name:  accounting.SyncWorkerJob,
		Every: accounting.SyncWorkerEvery,
		Run: func(ctx context.Context) error {
			n, err := svc.RunSyncWorker(ctx)
			if n > 0 {
				log.Info("accounting entries pushed", "entries", n)
			}
			return err
		},
	}); err != nil {
		return fmt.Errorf("jobs: %w", err)
	}
	return nil
}

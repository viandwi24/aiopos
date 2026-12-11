// Command api is the HTTP server (docs/decisions/0001-modular-monolith-go.md).
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // zone names must resolve on a minimal image (business timezone, issue #19)

	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/billing"
	billingprovider "pos/api/internal/core/billing/provider"
	"pos/api/internal/core/cash"
	cashapi "pos/api/internal/core/cash/api"
	"pos/api/internal/core/catalog"
	catalogapi "pos/api/internal/core/catalog/api"
	"pos/api/internal/core/customers"
	customersapi "pos/api/internal/core/customers/api"
	"pos/api/internal/core/devices"
	"pos/api/internal/core/payments"
	paymentsapi "pos/api/internal/core/payments/api"
	"pos/api/internal/core/payments/provider"
	"pos/api/internal/core/platform"
	platformapi "pos/api/internal/core/platform/api"
	"pos/api/internal/core/receipts"
	receiptsapi "pos/api/internal/core/receipts/api"
	"pos/api/internal/core/reports"
	"pos/api/internal/core/sales"
	salesapi "pos/api/internal/core/sales/api"
	"pos/api/internal/core/staff"
	staffapi "pos/api/internal/core/staff/api"
	"pos/api/internal/core/stock"
	stockapi "pos/api/internal/core/stock/api"
	coresync "pos/api/internal/core/sync"
	"pos/api/internal/core/tenancy"
	tenancyapi "pos/api/internal/core/tenancy/api"
	apihttp "pos/api/internal/http"
	"pos/api/internal/modules/attendance"
	"pos/api/internal/modules/bundles"
	"pos/api/internal/modules/commission"
	"pos/api/internal/modules/dailytally"
	"pos/api/internal/modules/fnbqrorder"
	"pos/api/internal/modules/fnbtables"
	imeimod "pos/api/internal/modules/imei"
	"pos/api/internal/modules/kitchen"
	"pos/api/internal/modules/loyalty"
	"pos/api/internal/modules/pricetypes"
	"pos/api/internal/modules/purchasing"
	"pos/api/internal/modules/recipes"
	"pos/api/internal/modules/units"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/buildinfo"
	"pos/api/internal/platform/config"
	"pos/api/internal/platform/db"
	"pos/api/internal/platform/jobs"
	"pos/api/internal/platform/logx"
	"pos/api/internal/platform/storage"
	"pos/api/internal/platform/stream"
	"pos/api/internal/platform/tenant"
)

const shutdownTimeout = 25 * time.Second

func main() {
	if err := run(); err != nil {
		slog.Error("api stopped", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return fmt.Errorf("configuration: %w", err)
	}
	log := logx.New(os.Stdout, cfg.LogLevel).With("version", buildinfo.Version, "commit", buildinfo.Commit)
	slog.SetDefault(log)
	log.Info("starting", "config", cfg)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	migrationsDir := cfg.MigrationsDir
	if migrationsDir == "" {
		if migrationsDir, err = db.FindMigrationsDir("."); err != nil {
			return err
		}
	}
	if cfg.MigrateOnStart {
		if _, err := db.Migrate(ctx, cfg.DatabaseURL, migrationsDir, log); err != nil {
			return fmt.Errorf("migrate: %w", err)
		}
	}

	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	authSvc, err := newAuth(cfg, pool, log)
	if err != nil {
		return err
	}

	syncSvc := coresync.New(tenant.New(pool), log)
	syncSvc.SetFutureTolerance(cfg.SyncFutureTolerance)
	registerSyncHandlers(syncSvc)

	found, err := newFoundation(tenant.New(pool), log)
	if err != nil {
		return err
	}
	// Billing decides trials, activation of modules and the plan limits (docs/specs/billing.md).
	billingSvc := newBilling(cfg, pool, found.Modules)
	found.Modules.SetGate(billingSvc)
	registerSyncEntitiesWith(syncSvc, found.Modules.Expires)
	registerKitchenSync(syncSvc, found.Modules)
	registerAttendanceSync(syncSvc, found.Modules, platform.Business{})
	registerQrOrderSync(syncSvc, found.Modules)
	registerStorefrontSync(syncSvc, found.Modules)
	registerDeviceRolesSync(syncSvc, found.Modules)
	registerTablesSync(syncSvc, found.Modules)
	registerLoyaltySync(syncSvc, found.Modules)
	registerUnitsSync(syncSvc, found.Modules)
	registerCommissionSync(syncSvc, found.Modules)
	registerBundlesSync(syncSvc)
	registerImeiSync(syncSvc, found.Modules)
	registerPriceTypesSync(syncSvc, found.Modules)
	registerOnlineSync(syncSvc, found.Modules)
	integrationsSvc, err := newIntegrations(tenant.New(pool), found, cfg, log)
	if err != nil {
		return err
	}
	accountingSvc, err := newAccountingService(tenant.New(pool), found.Modules, cfg)
	if err != nil {
		return err
	}
	if err := registerAccountingSyncJob(found.Jobs, accountingSvc, log); err != nil {
		return err
	}
	broadcastSvc, err := newBroadcastService(tenant.New(pool), found.Modules, cfg)
	if err != nil {
		return err
	}
	if err := registerBroadcastJob(found.Jobs, broadcastSvc, log); err != nil {
		return err
	}
	marketplaceSvc := newMarketplaceService(tenant.New(pool), found.Modules, cfg)
	if err := registerMarketplaceJob(found.Jobs, marketplaceSvc, log); err != nil {
		return err
	}
	paySvc := newPaymentIntents(cfg, pool, log, found.Modules)
	// CORE-38: the QRIS part of a recorded refund is asked of the provider after the fact, never in the cashier's way.
	if err := found.Bus.Subscribe(paySvc.RefundSubscription()); err != nil {
		return err
	}
	// CORE-38: a lost webhook must not strand a sale (pending charges are asked about), and a sub-merchant's approval
	// reaches us even when the notification does not.
	if err := found.Jobs.Add(jobs.Job{Name: payments.PollJob, Every: payments.PollEvery, Timeout: payments.PollTimeout,
		Run: func(ctx context.Context) error { _, err := paySvc.PollPending(ctx); return err }}); err != nil {
		return fmt.Errorf("jobs: %w", err)
	}
	if err := found.Jobs.Add(jobs.Job{Name: payments.MerchantRefreshJob, Every: payments.MerchantRefreshEvery, Timeout: payments.MerchantRefreshTimeout,
		Run: func(ctx context.Context) error { _, err := paySvc.RefreshStaleMerchants(ctx); return err }}); err != nil {
		return fmt.Errorf("jobs: %w", err)
	}
	if err := found.Jobs.Add(jobs.Job{Name: payments.RefundWorkerJob, Every: payments.RefundWorkerEvery, Timeout: payments.RefundWorkerTimeout,
		Run: func(ctx context.Context) error {
			n, err := paySvc.RunRefundWorker(ctx)
			if n > 0 {
				log.Info("provider refunds worked", "rows", n)
			}
			return err
		}}); err != nil {
		return fmt.Errorf("jobs: %w", err)
	}
	qrOrders := fnbqrorder.NewService(tenant.New(pool), found.Modules, time.Now, fnbqrorder.WithPayments(paySvc, paySvc, platform.NewSettings(tenant.New(pool))))
	storefrontSvc := newStorefrontService(tenant.New(pool), found.Modules, cfg, paySvc, paySvc)
	if err := registerStorefrontJob(found.Jobs, storefrontSvc, log); err != nil {
		return err
	}
	jobsCtx, stopJobs := context.WithCancel(ctx)
	found.Jobs.Start(jobsCtx)
	defer func() { // jobs finish their current pass before the pool closes
		stopJobs()
		found.Jobs.Wait()
	}()

	// Live signals to devices (GET /v1/stream): one LISTEN connection outside the pool.
	hub := stream.NewHub(log)
	go hub.Listen(jobsCtx, func(ctx context.Context) (*pgx.Conn, error) { return pgx.Connect(ctx, cfg.DatabaseURL) }, nil)

	tallySvc := dailytally.NewService(tenant.New(pool), found.Modules, platform.Business{}, time.Now)

	// Full data exports are built in the background (CORE-36); shutdown waits for a build in progress.
	exportsSvc := platform.NewExports(jobsCtx, tenant.New(pool), platform.ExportOptions{Log: log})
	defer exportsSvc.Wait()

	devSvc := devices.New(tenant.New(pool), authSvc, syncSvc)
	devSvc.SetIdleAfter(cfg.DeviceIdleAfter)
	devSvc.SetRoleLimit(cfg.DeviceRoleLimit)
	devSvc.SetPlanLimits(billingSvc)
	staffSvc := staff.New(tenant.New(pool)).WithPlanLimits(billingSvc)
	tenancySvc := tenancy.New(tenant.New(pool), tenancyapi.Limits{
		MaxBusinessesPerAccount: cfg.MaxBusinessesPerAccount, FreePlanMaxOutlets: cfg.FreePlanMaxOutlets})
	tenancySvc.SetPlanLimits(billingSvc)
	reportsSvc := reports.New(tenant.New(pool), platform.Business{})
	reportsSvc.SetPlanLimits(billingSvc)
	fileStore, err := storage.Open(storage.Config{Driver: cfg.StorageDriver, LocalDir: cfg.StorageLocalDir, S3: storage.S3Config{
		Endpoint: cfg.S3Endpoint, Region: cfg.S3Region, Bucket: cfg.S3Bucket, AccessKey: cfg.S3AccessKeyID, SecretKey: cfg.S3SecretAccessKey}})
	if err != nil {
		return fmt.Errorf("file storage: %w", err)
	}
	filesSvc := platform.NewFiles(tenant.New(pool), fileStore, cfg.StorageMaxBytes)
	storefrontSvc.SetFiles(filesSvc) // product photos on the public shop page
	handler := apihttp.New(apihttp.Deps{
		Log:                log,
		Auth:               authSvc,
		Catalog:            catalog.New(tenant.New(pool)).WithUnits(units.NewImportHook(found.Modules)),
		Staff:              staffSvc,
		Tenancy:            tenancySvc,
		Billing:            billingSvc,
		Sync:               syncSvc,
		Metrics:            newMetrics(pool),
		MetricsToken:       cfg.MetricsToken,
		Devices:            devSvc,
		Roles:              devSvc,
		Outlets:            devSvc,
		Settings:           platform.NewSettings(tenant.New(pool)),
		Onboarding:         platform.NewOnboarding(tenant.New(pool), nil),
		Audit:              platform.NewAudit(tenant.New(pool)),
		SignIns:            platform.NewSignIns(tenant.New(pool)),
		Exports:            exportsSvc,
		Support:            platform.NewSupport(tenant.New(pool), platform.SupportOptions{}),
		PaymentMethods:     payments.New(tenant.New(pool)),
		DiscountPresets:    sales.NewPresets(tenant.New(pool)),
		PaymentIntents:     paySvc,
		PaymentRouting:     paySvc,
		PaymentReconcile:   paySvc,
		PitiAccounts:       paySvc,
		PublicBaseURL:      cfg.PublicBaseURL,
		Customers:          customers.New(tenant.New(pool)),
		Modules:            found.Modules,
		Tally:              tallySvc,
		FnbTables:          fnbtables.NewService(tenant.New(pool), found.Modules),
		FnbQrPublic:        qrOrders,
		FnbQrAdmin:         qrOrders,
		Storefront:         storefrontSvc,
		Recipes:            recipes.NewService(tenant.New(pool), found.Modules, time.Now),
		Accounting:         accountingSvc,
		Purchasing:         invoicePurchasing(purchasing.NewService(tenant.New(pool), found.Modules, platform.Business{}, stock.Purchases{}, newRecipesIngredients(), time.Now), cfg, fileStore, filesSvc),
		Attendance:         attendance.NewService(tenant.New(pool), found.Modules, platform.Business{}, time.Now),
		Commission:         commission.NewService(tenant.New(pool), found.Modules),
		Kitchen:            kitchen.NewService(tenant.New(pool), found.Modules, platform.Business{}, time.Now),
		Loyalty:            loyalty.NewService(tenant.New(pool), found.Modules),
		Units:              units.NewService(tenant.New(pool), found.Modules),
		Bundles:            bundles.NewService(tenant.New(pool), found.Modules),
		Imei:               imeimod.NewService(tenant.New(pool), found.Modules).WithTransfers(stock.New(tenant.New(pool))),
		PriceTypes:         pricetypes.NewService(tenant.New(pool), found.Modules),
		OnlineOrders:       newOnlineService(tenant.New(pool), found.Modules, cfg),
		Broadcast:          broadcastSvc,
		Integrations:       integrationsSvc,
		Marketplace:        marketplaceSvc,
		Reports:            reportsSvc,
		Stock:              stock.New(tenant.New(pool)),
		Receipts:           receipts.New(tenant.New(pool), receiptsapi.DefaultValidity, nil).WithLineNotes(bundles.ReceiptNotes),
		Files:              filesSvc,
		UploadMaxBytes:     cfg.StorageMaxBytes,
		Stream:             hub,
		OpenOrders:         sales.NewOpenOrders(tenant.New(pool)),
		ProxyHops:          cfg.ProxyHops,
		ClientIPHeader:     cfg.ClientIPHeader,
		SecureCookies:      strings.HasPrefix(cfg.PublicBaseURL, "https://"),
		CORSAllowedOrigins: cfg.CORSAllowedOrigins,
		Idempotency:        &db.IdempotencyStore{Pool: pool},
		IdempotencyKey:     []byte(cfg.SessionSecret),
		Ready: func(ctx context.Context) error {
			pending, err := db.Pending(ctx, pool, migrationsDir)
			if err != nil {
				return err
			}
			if pending > 0 {
				return fmt.Errorf("%d migrations not applied", pending)
			}
			return nil
		},
	})

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       120 * time.Second,
		// No WriteTimeout: /v1/stream is a long-lived SSE response. Handlers set their own deadline.
		ErrorLog: slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}

	errc := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", srv.Addr)
		errc <- srv.ListenAndServe()
	}()

	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-ctx.Done():
		log.Info("shutting down")
	}
	shutCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	// Open SSE streams never go idle on their own: end them (bye "shutdown") first, or Shutdown
	// waits for them until its timeout.
	hub.CloseAll(stream.ByeShutdown)
	if err := srv.Shutdown(shutCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	return nil
}

// newPaymentIntents builds the QRIS flow with the configured provider adapter. Only the mock exists
// (PAYMENT_PROVIDER=mock, refused in production by config.Load); "none" leaves QRIS off.
func newPaymentIntents(cfg config.Config, pool tenant.Starter, log *slog.Logger, modules platformapi.Modules) *payments.IntentService {
	run := tenant.New(pool)
	opt := payments.IntentOptions{TTL: cfg.PaymentIntentTTL, OrphanAfter: cfg.PaymentOrphanAfter, Log: log,
		Secrets: cfg.Payments.CredentialsKeys, Modules: modules, PublicBaseURL: cfg.PublicBaseURL}
	if cfg.PaymentProvider == config.PaymentProviderMock {
		opt.Provider = provider.Mock{Secret: []byte(cfg.PaymentMockWebhookSecret), Ledger: payments.InboxLedger(run, provider.MockCode), Tombs: &provider.Tombstones{}}
		opt.Simulator = true
	}
	// The second sandbox provider (PKG-03): reachable through routes, never the default.
	if cfg.PaymentMock2Enabled {
		opt.Providers = append(opt.Providers, provider.Mock2{Secret: []byte(cfg.PaymentMock2WebhookSecret), Ledger: payments.InboxLedger(run, provider.Mock2Code), Tombs: &provider.Tombstones{}})
		opt.Simulator = true
	}
	registerPiti(cfg, &opt, log)
	return payments.NewIntents(run, opt)
}

// newBilling builds the billing service with the configured provider adapter. Only the mock exists
// (BILLING_PROVIDER=mock, refused in production by config.Load); "none" leaves invoices off.
func newBilling(cfg config.Config, pool tenant.Starter, modules platformapi.Modules) *billing.Service {
	opt := billing.Options{Enforce: cfg.BillingEnforce}
	if cfg.BillingProvider == config.PaymentProviderMock {
		opt.Provider = billingprovider.Mock{Secret: []byte(cfg.BillingMockWebhookSecret)}
		opt.Simulator = true
	}
	return billing.New(tenant.New(pool), modules, opt)
}

// newAuth builds the account service. One-time codes go through a mock sender: the log (dev) or a
// fixed code (staging). config.Load refuses production until a real provider exists, so there is
// no path where a mock reaches real users.
func newAuth(cfg config.Config, pool tenant.Starter, log *slog.Logger) (*auth.Service, error) {
	acfg := auth.Config{Secret: []byte(cfg.SessionSecret), Argon: auth.DefaultArgon}
	var sender auth.OTPSender
	switch cfg.OTPMode {
	case config.OTPModeFixed:
		acfg.FixedOTP = cfg.OTPFixedCode
		sender = auth.MockSender{Log: log, Quiet: true}
	default:
		sender = auth.MockSender{Log: log}
	}
	svc, err := auth.New(tenant.New(pool), sender, nil, acfg)
	if err != nil {
		return nil, fmt.Errorf("auth: %w", err)
	}
	return svc, nil
}

// registerSyncEntities says which entities devices download and pull. The order is the download
// order: a category comes before the products that refer to it. Add the next domain's readers here
// (customers, stock, ...) as they get one.
func registerSyncEntities(s *coresync.Service) { registerSyncEntitiesWith(s, nil) }

// registerSyncEntitiesWith is registerSyncEntities for a server where billing may not enforce: modulesExpire says
// whether an ended module trial switches the module off on the tablet (nil: it does).
func registerSyncEntitiesWith(s *coresync.Service, modulesExpire func() bool) {
	s.RegisterEntity(catalogapi.EntityCategory, catalog.CategoryReader())
	s.RegisterEntity(catalogapi.EntityModifierGroup, catalog.ModifierGroupReader())
	s.RegisterEntity(catalogapi.EntityProduct, catalog.ProductReader())
	s.RegisterEntity(staffapi.EntityStaff, staff.Reader())
	s.RegisterEntity(platform.SettingsEntity, platform.SettingsReader())
	s.RegisterEntity(paymentsapi.EntityPaymentMethod, payments.MethodReader())
	s.RegisterEntity(salesapi.EntityDiscountPreset, sales.PresetReader())
	s.RegisterEntity(customersapi.EntityCustomer, customers.CustomerReader())
	s.RegisterEntity(customersapi.EntityReceivable, customers.ReceivableReader())
	s.RegisterEntity(platform.ChangeEntity, platform.ModuleReaderFor(time.Now, modulesExpire))
	s.RegisterEntity(salesapi.EntityOpenOrder, sales.OpenOrderReader())
}

// registerSyncHandlers says which mutations devices may push. Add the next domain's handlers here
// (shift.open, order.void, ...) as they get one; core/sync answers a type nobody registered with
// a rejection, so a device never loses a mutation silently.
func registerSyncHandlers(s *coresync.Service) {
	s.Register(salesapi.MutationOrderComplete, sales.OrderComplete())
	s.Register(salesapi.MutationOrderSaveOpen, sales.OrderSaveOpen())
	s.Register(salesapi.MutationOrderLinesChanged, sales.OrderLinesChanged())
	s.Register(salesapi.MutationOrderSplit, sales.OrderSplit())
	s.Register(salesapi.MutationOrderAddPayment, sales.OrderAddPayment())
	s.Register(salesapi.MutationOrderVoid, sales.OrderVoid())
	s.Register(salesapi.MutationRefundCreate, sales.RefundCreate())
	s.Register(cashapi.MutationShiftOpen, cash.ShiftOpen())
	s.Register(cashapi.MutationShiftClose, cash.ShiftClose())
	s.Register(cashapi.MutationShiftNote, cash.ShiftNote())
	s.Register(cashapi.MutationCashMovement, cash.CashMovement())
	s.Register(customersapi.MutationCustomerUpsert, customers.CustomerUpsert())
	s.Register(customersapi.MutationReceivablePayment, customers.ReceivablePayment())
	s.Register(stockapi.MutationStockAdjust, stock.Adjust())
	s.Register(receiptsapi.MutationReceiptLink, receipts.Link())
}

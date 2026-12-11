package main

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	coreplatform "pos/api/internal/core/platform"
	platformapi "pos/api/internal/core/platform/api"
	"pos/api/internal/core/stock"
	coresync "pos/api/internal/core/sync"
	"pos/api/internal/modules/accounting"
	"pos/api/internal/modules/attendance"
	"pos/api/internal/modules/broadcast"
	"pos/api/internal/modules/bundles"
	"pos/api/internal/modules/commission"
	"pos/api/internal/modules/dailytally"
	"pos/api/internal/modules/fnbqrorder"
	"pos/api/internal/modules/fnbtables"
	"pos/api/internal/modules/imei"
	"pos/api/internal/modules/kitchen"
	kitchenapi "pos/api/internal/modules/kitchen/api"
	"pos/api/internal/modules/loyalty"
	"pos/api/internal/modules/marketplace"
	"pos/api/internal/modules/onlineorders"
	"pos/api/internal/modules/pitiown"
	"pos/api/internal/modules/pricetypes"
	"pos/api/internal/modules/purchasing"
	"pos/api/internal/modules/recipes"
	"pos/api/internal/modules/storefront"
	"pos/api/internal/modules/units"
	"pos/api/internal/platform/events"
	"pos/api/internal/platform/ext"
	"pos/api/internal/platform/jobs"
	"pos/api/internal/platform/modules"
	"pos/api/internal/platform/tenant"
)

// outboxEvery is how often the dispatcher looks for new events. Two seconds keeps a module's
// reaction close to the sale without a poll storm; a LISTEN/NOTIFY wake-up can replace it later.
const outboxEvery = 2 * time.Second

// foundation is the module system of the process: registry, ext validator, module switches and the
// job runner that delivers outbox events. insights.daily_tally is the first module; the phase 2
// modules add themselves in registerModules.
type foundation struct {
	Registry *modules.Registry
	Ext      *ext.Validator
	Modules  *coreplatform.Modules
	Jobs     *jobs.Runner
	Bus      *events.Bus // so a later step can add a core subscription (integrations)
}

func newFoundation(run *tenant.Runner, log *slog.Logger) (*foundation, error) {
	bus := events.NewBus()
	validator := ext.NewValidator()
	registry := modules.NewRegistry(bus, validator)
	if err := registerModules(registry); err != nil {
		return nil, err
	}
	// Core reactions to events (Module ""): always on, whatever modules a business has.
	if err := bus.Subscribe(stock.Subscription()); err != nil {
		return nil, fmt.Errorf("core subscriptions: %w", err)
	}
	switches := coreplatform.New(run, registry, time.Now)

	dispatcher := events.NewDispatcher(run, bus, switches.ActiveKeys, events.Config{Logger: log})
	runner := jobs.New(log)
	err := runner.Add(jobs.Job{
		Name:  "outbox.dispatch",
		Every: outboxEvery,
		Run: func(ctx context.Context) error {
			_, err := dispatcher.Dispatch(ctx)
			return err
		},
	})
	if err != nil {
		return nil, fmt.Errorf("jobs: %w", err)
	}
	// ADR-0008: stock_balances must stay the sum of stock_movements; checked daily, never repaired.
	checker := stock.NewBalanceChecker(run, log)
	if err := runner.Add(jobs.Job{
		Name:    stock.BalanceCheckJob,
		Every:   stock.BalanceCheckEvery,
		Timeout: 10 * time.Minute,
		Run: func(ctx context.Context) error {
			_, err := checker.Run(ctx)
			return err
		},
	}); err != nil {
		return nil, fmt.Errorf("jobs: %w", err)
	}
	return &foundation{Registry: registry, Ext: validator, Modules: switches, Jobs: runner, Bus: bus}, nil
}

// registerModules is the one place where compiled-in modules are listed (module-system.md section 1).
// A module is switched on per business (business_modules); registering only makes it exist.
func registerModules(r *modules.Registry) error {
	if err := r.Register(dailytally.Module()); err != nil {
		return err
	}
	if err := r.Register(recipes.Module()); err != nil {
		return err
	}
	if err := r.Register(accounting.Module()); err != nil {
		return err
	}
	if err := r.Register(fnbtables.Module()); err != nil {
		return err
	}
	if err := r.Register(attendance.Module()); err != nil {
		return err
	}
	if err := r.Register(kitchen.Module()); err != nil {
		return err
	}
	if err := r.Register(fnbqrorder.Module()); err != nil {
		return err
	}
	if err := r.Register(onlineorders.Module()); err != nil {
		return err
	}
	if err := r.Register(broadcast.Module()); err != nil {
		return err
	}
	if err := r.Register(purchasing.Module()); err != nil {
		return err
	}
	if err := r.Register(marketplace.Module()); err != nil {
		return err
	}
	if err := r.Register(commission.Module()); err != nil {
		return err
	}
	if err := r.Register(pricetypes.Module()); err != nil {
		return err
	}
	if err := r.Register(loyalty.Module()); err != nil {
		return err
	}
	if err := r.Register(storefront.Module()); err != nil {
		return err
	}
	if err := r.Register(units.Module(stock.Units{})); err != nil {
		return err
	}
	if err := r.Register(bundles.Module(stock.Bundles{})); err != nil {
		return err
	}
	if err := r.Register(imei.Module()); err != nil {
		return err
	}
	// CORE-38: a switch only; the keys and the provider live in core/payments.
	return r.Register(pitiown.Module())
}

// registerKitchenSync lets devices pull kitchen tickets and stations and push ticket status (MOD-02).
// The entities are served to every device; whether the module is on decides what the app shows.
func registerKitchenSync(s *coresync.Service, switches platformapi.Modules) {
	h := kitchen.NewHandlers(switches)
	s.RegisterEntity(kitchenapi.EntityStation, kitchen.StationReader())
	s.RegisterEntity(kitchenapi.EntityTicket, kitchen.TicketReader())
	s.Register(kitchenapi.MutationTicketStatus, h.TicketStatus())
	s.Register(kitchenapi.MutationResend, h.Resend())
}

// Package api is the public surface of the platform domain: which modules a business has switched
// on (docs/architecture/module-system.md section 4). Other domains and HTTP handlers see only this package.
package api

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/platform/apperr"
)

// Module status in business_modules.
const (
	StatusTrial    = "trial"
	StatusActive   = "active"
	StatusDisabled = "disabled"
)

// BusinessModule is one module's state for one business. A trial whose end has passed is reported
// as StatusDisabled, because that is how it behaves.
type BusinessModule struct {
	Key         string
	Name        string   // display name from the module's manifest
	DependsOn   []string // manifest prerequisites; never nil in List, Enable and Disable results
	Status      string
	TrialEndsAt *time.Time
	// PaidUntil is the end of the paid period (docs/specs/billing.md); nil when the module is not
	// metered. An active module whose PaidUntil has passed is reported as StatusDisabled.
	PaidUntil  *time.Time
	EnabledAt  *time.Time
	DisabledAt *time.Time
}

// Active reports whether the module runs for the business.
func (m BusinessModule) Active() bool { return m.Status == StatusActive || m.Status == StatusTrial }

// Actor is who switched the module. Either membership (admin web) or device may be set.
type Actor struct {
	MembershipID uuid.NullUUID
	UserID       uuid.NullUUID
	DeviceID     uuid.NullUUID
}

// Problem codes (docs/architecture/api-conventions.md section 3).
var (
	ErrUnknownModule     = apperr.New(apperr.KindNotFound, "module_unknown", "Modul tidak dikenal")
	ErrDependencyMissing = apperr.New(apperr.KindConflict, "module_dependency_missing", "Modul prasyarat belum aktif")
	ErrHasDependents     = apperr.New(apperr.KindConflict, "module_has_dependents", "Modul masih dipakai modul lain")
)

// ModuleHistory is what a business already did with a module, for the billing gate.
type ModuleHistory struct {
	// TrialUsed: the module had a trial before (its trial end is on record).
	TrialUsed bool
	// PaidUntil is the end of an earlier paid period, nil when never metered.
	PaidUntil *time.Time
}

// ActivationGate is billing's say in switching a module on (docs/specs/billing.md section "Masa coba").
// core/platform never imports billing: the server wires an implementation with SetGate. Without a gate
// (tests of other domains) a module has its manifest trial days and is activated freely.
type ActivationGate interface {
	// Enforced says whether an ended trial or an unpaid period switches a module off. False: they only inform.
	Enforced() bool
	// TrialDays is the length of the first trial of key; manifestDays is what the manifest says.
	TrialDays(ctx context.Context, tx pgx.Tx, key string, manifestDays int) (int, error)
	// Activate is asked when the module would go active without a trial. It returns the paid-until to
	// store (nil: not metered) or an error that refuses the switch.
	Activate(ctx context.Context, tx pgx.Tx, key string, h ModuleHistory) (*time.Time, error)
}

// Modules switches modules on and off and answers which are on.
type Modules interface {
	// Enable switches a module on: a trial the first time when the module has trial days, active
	// otherwise. Enabling an active module changes nothing and publishes nothing.
	Enable(ctx context.Context, businessID uuid.UUID, key string, by Actor) (BusinessModule, error)
	// Disable switches a module off. Its data stays, so enabling it again brings everything back.
	Disable(ctx context.Context, businessID uuid.UUID, key string, by Actor) (BusinessModule, error)
	// List returns the state of every registered module (disabled when never enabled).
	List(ctx context.Context, businessID uuid.UUID) ([]BusinessModule, error)
	// ActiveKeys returns the active module keys of the business of tx. It runs inside the caller's
	// transaction so a check and the work it guards see the same state.
	ActiveKeys(ctx context.Context, tx pgx.Tx) (map[string]bool, error)
	// CheckDependencies refuses (409 module_dependency_missing, 404 module_unknown) when key could not be
	// switched on now. It runs in the caller's transaction.
	CheckDependencies(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, key string) error
	// ApplyPaid marks key paid until the given time: active, with its trial history kept. It runs in the
	// caller's transaction (billing pays an invoice and switches the module in one commit) and writes the
	// change_log row and audit entry; the module.enabled event only when the module was not running.
	ApplyPaid(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, key string, until time.Time, by Actor) (BusinessModule, error)
}

// Business answers what a module needs to know about the business it runs for.
type Business interface {
	// Timezone returns the IANA time zone of the business of tx (default Asia/Jakarta). Modules keep
	// hours in UTC and convert only when they report (apps/api/AGENTS.md).
	Timezone(ctx context.Context, tx pgx.Tx) (string, error)
}

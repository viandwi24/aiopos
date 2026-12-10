// Package platform implements the module switches of a business (docs/specs/platform.md,
// docs/architecture/module-system.md section 4). Which modules exist is decided by the registry
// compiled into the server; which are on for a business is the business_modules table.
package platform

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/platform/api"
	"pos/api/internal/core/platform/store"
	"pos/api/internal/platform/events"
	"pos/api/internal/platform/modules"
	"pos/api/internal/platform/tenant"
)

// Events announced by this domain (events.md section 3).
const (
	EventModuleEnabled  = "module.enabled"
	EventModuleDisabled = "module.disabled"
)

// ChangeEntity is the change_log entity devices pull to learn that a module was switched, so they
// load or drop its components (module-system.md section 4, step 2).
const ChangeEntity = "business_module"

// Modules is the implementation of api.Modules.
type Modules struct {
	run  *tenant.Runner
	reg  *modules.Registry
	now  func() time.Time
	gate api.ActivationGate
}

var _ api.Modules = (*Modules)(nil)

// New returns the module service. now is time.Now in production; tests pass a fixed clock.
func New(run *tenant.Runner, reg *modules.Registry, now func() time.Time) *Modules {
	if now == nil {
		now = time.Now
	}
	return &Modules{run: run, reg: reg, now: now}
}

// SetGate installs billing's say in trials and activation. Call it once at start-up, before serving.
func (s *Modules) SetGate(g api.ActivationGate) { s.gate = g }

// Expires says whether an ended trial or an unpaid period switches a module off. It does, unless billing is
// installed and not enforcing (BILLING_ENFORCE off): then those dates only inform and modules stay on.
func (s *Modules) Expires() bool { return s.gate == nil || s.gate.Enforced() }

// expiryClock is the instant a module's end dates are compared with: the real one, or the zero time (before every
// date) when nothing expires.
func (s *Modules) expiryClock(now time.Time) time.Time {
	if s.Expires() {
		return now
	}
	return time.Time{}
}

// ChangeEntityID is the id a device sees in change_log for a module of a business. business_modules
// has a composite key, and change_log wants a uuid, so the id is derived: the same module always
// maps to the same id.
func ChangeEntityID(businessID uuid.UUID, key string) uuid.UUID {
	return uuid.NewSHA1(businessID, []byte("business_module:"+key))
}

// ActiveKeys implements api.Modules.
func (s *Modules) ActiveKeys(ctx context.Context, tx pgx.Tx) (map[string]bool, error) {
	bid, ok := tenant.BusinessID(ctx)
	if !ok {
		return nil, tenant.ErrMissingBusiness
	}
	keys, err := store.New(tx).ActiveModuleKeys(ctx, store.ActiveModuleKeysParams{BusinessID: bid, Now: s.expiryClock(s.now())})
	if err != nil {
		return nil, fmt.Errorf("active modules: %w", err)
	}
	out := make(map[string]bool, len(keys))
	for _, k := range keys {
		out[k] = true
	}
	return out, nil
}

// Enable implements api.Modules.
func (s *Modules) Enable(ctx context.Context, businessID uuid.UUID, key string, by api.Actor) (api.BusinessModule, error) {
	mf, ok := s.reg.Get(key)
	if !ok {
		return api.BusinessModule{}, api.ErrUnknownModule.WithDetail("Modul %q tidak ada di server ini.", key)
	}
	var result api.BusinessModule
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		now := s.now().UTC()
		active, err := s.ActiveKeys(tenant.WithBusiness(ctx, businessID), tx)
		if err != nil {
			return err
		}
		if active[key] {
			cur, err := q.GetBusinessModuleForUpdate(ctx, store.GetBusinessModuleForUpdateParams{BusinessID: businessID, ModuleKey: key})
			if err != nil {
				return fmt.Errorf("read module: %w", err)
			}
			result = view(cur, s.expiryClock(now))
			return nil
		}
		for _, dep := range mf.DependsOn {
			if !active[dep] {
				return api.ErrDependencyMissing.WithDetail("Nyalakan %s lebih dulu.", dep)
			}
		}

		prev, err := q.GetBusinessModuleForUpdate(ctx, store.GetBusinessModuleForUpdateParams{BusinessID: businessID, ModuleKey: key})
		first := errors.Is(err, pgx.ErrNoRows)
		if err != nil && !first {
			return fmt.Errorf("read module: %w", err)
		}
		trialDays := mf.TrialDays
		if s.gate != nil {
			if trialDays, err = s.gate.TrialDays(ctx, tx, key, mf.TrialDays); err != nil {
				return err
			}
		}
		p := store.UpsertBusinessModuleParams{BusinessID: businessID, ModuleKey: key, Status: api.StatusActive, EnabledAt: &now}
		// One trial per business and module. A later enable after the trial (or after a switch off)
		// is a plain activation, which billing may refuse (SetGate); switching on again while the
		// trial still runs keeps the trial and its end date.
		if first && trialDays > 0 {
			end := now.AddDate(0, 0, trialDays)
			p.Status, p.TrialEndsAt = api.StatusTrial, &end
		} else if !first {
			p.TrialEndsAt, p.PaidUntil = prev.TrialEndsAt, prev.PaidUntil
			// Switched off and on again while the trial still runs: it is still the trial (same end),
			// not a free upgrade to a permanent activation.
			if prev.TrialEndsAt != nil && prev.TrialEndsAt.After(now) {
				p.Status = api.StatusTrial
			}
		}
		if p.Status == api.StatusActive && s.gate != nil {
			h := api.ModuleHistory{}
			if !first {
				h = api.ModuleHistory{TrialUsed: prev.TrialEndsAt != nil, PaidUntil: prev.PaidUntil}
			}
			if p.PaidUntil, err = s.gate.Activate(ctx, tx, key, h); err != nil {
				return err
			}
		}
		row, err := q.UpsertBusinessModule(ctx, p)
		if err != nil {
			return fmt.Errorf("enable module: %w", err)
		}
		result = view(row, s.expiryClock(now))
		return s.announce(ctx, tx, businessID, key, EventModuleEnabled, row.Status, by)
	})
	result.Name, result.DependsOn = mf.Name, deps(mf.DependsOn)
	return result, err
}

// Disable implements api.Modules.
func (s *Modules) Disable(ctx context.Context, businessID uuid.UUID, key string, by api.Actor) (api.BusinessModule, error) {
	mf, ok := s.reg.Get(key)
	if !ok {
		return api.BusinessModule{}, api.ErrUnknownModule.WithDetail("Modul %q tidak ada di server ini.", key)
	}
	var result api.BusinessModule
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		now := s.now().UTC()
		active, err := s.ActiveKeys(tenant.WithBusiness(ctx, businessID), tx)
		if err != nil {
			return err
		}
		cur, err := q.GetBusinessModuleForUpdate(ctx, store.GetBusinessModuleForUpdateParams{BusinessID: businessID, ModuleKey: key})
		if errors.Is(err, pgx.ErrNoRows) {
			result = api.BusinessModule{Key: key, Status: api.StatusDisabled}
			return nil
		}
		if err != nil {
			return fmt.Errorf("read module: %w", err)
		}
		if !active[key] {
			result = view(cur, s.expiryClock(now))
			return nil
		}
		for _, dep := range s.reg.Dependents(key) {
			if active[dep] {
				return api.ErrHasDependents.WithDetail("Matikan %s lebih dulu.", dep)
			}
		}
		row, err := q.UpsertBusinessModule(ctx, store.UpsertBusinessModuleParams{
			BusinessID: businessID, ModuleKey: key, Status: api.StatusDisabled,
			TrialEndsAt: cur.TrialEndsAt, EnabledAt: cur.EnabledAt, DisabledAt: &now, PaidUntil: cur.PaidUntil,
		})
		if err != nil {
			return fmt.Errorf("disable module: %w", err)
		}
		result = view(row, s.expiryClock(now))
		return s.announce(ctx, tx, businessID, key, EventModuleDisabled, row.Status, by)
	})
	result.Name, result.DependsOn = mf.Name, deps(mf.DependsOn)
	return result, err
}

// List implements api.Modules.
func (s *Modules) List(ctx context.Context, businessID uuid.UUID) ([]api.BusinessModule, error) {
	var rows []store.BusinessModule
	err := s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		rows, err = store.New(tx).ListBusinessModules(ctx, businessID)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("list modules: %w", err)
	}
	byKey := map[string]store.BusinessModule{}
	for _, r := range rows {
		byKey[r.ModuleKey] = r
	}
	now := s.now()
	out := make([]api.BusinessModule, 0, len(s.reg.Keys()))
	for _, key := range s.reg.Keys() {
		mf, _ := s.reg.Get(key)
		m := api.BusinessModule{Key: key, Status: api.StatusDisabled}
		if r, ok := byKey[key]; ok {
			m = view(r, s.expiryClock(now))
		}
		m.Name, m.DependsOn = mf.Name, deps(mf.DependsOn)
		out = append(out, m)
	}
	return out, nil
}

// announce writes everything that follows a switch, in the transaction of the switch itself: the
// outbox event, the change_log row devices pull, and the audit entry.
func (s *Modules) announce(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, key, eventType, status string, by api.Actor) error {
	ev, err := events.New(eventType, businessID, map[string]any{"module_key": key, "status": status})
	if err != nil {
		return err
	}
	ev.ActorID, ev.DeviceID = by.MembershipID, by.DeviceID
	if err := events.Publish(ctx, tx, ev); err != nil {
		return err
	}
	q := store.New(tx)
	if err := q.InsertChangeLog(ctx, store.InsertChangeLogParams{
		BusinessID: businessID, Entity: ChangeEntity, EntityID: ChangeEntityID(businessID, key), Op: "upsert",
	}); err != nil {
		return fmt.Errorf("change log: %w", err)
	}
	data, _ := json.Marshal(map[string]any{"module_key": key, "status": status})
	_, err = q.InsertAuditLog(ctx, store.InsertAuditLogParams{
		BusinessID: businessID, ActorMembershipID: by.MembershipID, ActorUserID: by.UserID, DeviceID: by.DeviceID,
		Action: eventType, TargetType: pgtype.Text{String: ChangeEntity, Valid: true}, Data: data,
	})
	if err != nil {
		return fmt.Errorf("audit: %w", err)
	}
	return nil
}

func view(r store.BusinessModule, now time.Time) api.BusinessModule {
	m := api.BusinessModule{Key: r.ModuleKey, Status: r.Status, TrialEndsAt: r.TrialEndsAt, PaidUntil: r.PaidUntil, EnabledAt: r.EnabledAt, DisabledAt: r.DisabledAt}
	if r.Status == api.StatusTrial && r.TrialEndsAt != nil && !r.TrialEndsAt.After(now) {
		m.Status = api.StatusDisabled // trial over: it no longer runs (module-system.md section 4, step 4)
	}
	if r.Status == api.StatusActive && r.PaidUntil != nil && !r.PaidUntil.After(now) {
		m.Status = api.StatusDisabled // paid period over (docs/specs/billing.md)
	}
	return m
}

// CheckDependencies implements api.Modules.
func (s *Modules) CheckDependencies(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, key string) error {
	mf, ok := s.reg.Get(key)
	if !ok {
		return api.ErrUnknownModule.WithDetail("Modul %q tidak ada di server ini.", key)
	}
	active, err := s.ActiveKeys(tenant.WithBusiness(ctx, businessID), tx)
	if err != nil {
		return err
	}
	for _, dep := range mf.DependsOn {
		if !active[dep] {
			return api.ErrDependencyMissing.WithDetail("Nyalakan %s lebih dulu.", dep)
		}
	}
	return nil
}

// ApplyPaid implements api.Modules.
func (s *Modules) ApplyPaid(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, key string, until time.Time, by api.Actor) (api.BusinessModule, error) {
	mf, ok := s.reg.Get(key)
	if !ok {
		return api.BusinessModule{}, api.ErrUnknownModule.WithDetail("Modul %q tidak ada di server ini.", key)
	}
	q := store.New(tx)
	now := s.now().UTC()
	active, err := s.ActiveKeys(tenant.WithBusiness(ctx, businessID), tx)
	if err != nil {
		return api.BusinessModule{}, err
	}
	cur, err := q.GetBusinessModuleForUpdate(ctx, store.GetBusinessModuleForUpdateParams{BusinessID: businessID, ModuleKey: key})
	first := errors.Is(err, pgx.ErrNoRows)
	if err != nil && !first {
		return api.BusinessModule{}, fmt.Errorf("read module: %w", err)
	}
	p := store.UpsertBusinessModuleParams{
		BusinessID: businessID, ModuleKey: key, Status: api.StatusActive, EnabledAt: &now,
		TrialEndsAt: cur.TrialEndsAt, PaidUntil: &until,
	}
	if active[key] && !first {
		p.EnabledAt, p.DisabledAt = cur.EnabledAt, cur.DisabledAt
	}
	row, err := q.UpsertBusinessModule(ctx, p)
	if err != nil {
		return api.BusinessModule{}, fmt.Errorf("apply paid module: %w", err)
	}
	out := view(row, s.expiryClock(now))
	out.Name, out.DependsOn = mf.Name, deps(mf.DependsOn)
	if !active[key] {
		return out, s.announce(ctx, tx, businessID, key, EventModuleEnabled, row.Status, by)
	}
	// Already running (a trial becoming paid, or a renewal): tablets learn the new end of the period.
	if err := q.InsertChangeLog(ctx, store.InsertChangeLogParams{
		BusinessID: businessID, Entity: ChangeEntity, EntityID: ChangeEntityID(businessID, key), Op: "upsert",
	}); err != nil {
		return api.BusinessModule{}, fmt.Errorf("change log: %w", err)
	}
	return out, nil
}

// deps copies the manifest prerequisites so a result never shares the registry's slice and is never nil.
func deps(d []string) []string { return append([]string{}, d...) }

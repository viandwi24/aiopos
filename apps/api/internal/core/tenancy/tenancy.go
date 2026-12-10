// Package tenancy implements creating a business with its first outlet, the businesses of an
// account, the settings preset and extra outlets (docs/specs/tenancy.md, CORE-01, 02, 03).
//
// A business is created in one transaction of its own business id: the business, its settings, the
// first outlet, the owner membership, the audit entry and the event commit together or not at all.
// Which account may call is decided before this package (routepolicy.go); the business id of a
// request never comes from its body, except here, where the client names the id of the business it
// is creating so that a repeated request is recognised.
package tenancy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	billing "pos/api/internal/core/billing/api"
	"pos/api/internal/core/tenancy/api"
	"pos/api/internal/core/tenancy/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/events"
	"pos/api/internal/platform/tenant"
)

// Events announced by this domain (events.md section 3).
const (
	EventBusinessCreated = "business.created"
	EventSettingsChanged = "settings.changed"
)

// SettingsEntity is the change_log entity a tablet pulls to learn that its settings changed. It is
// the same entity core/platform serves (device_sync.go), with the business id as entity id.
const SettingsEntity = "settings"

// Service implements api.Service.
type Service struct {
	run    *tenant.Runner
	limits api.Limits
	plans  billing.Limits // nil: the FreePlanMaxOutlets fallback below
}

var _ api.Service = (*Service)(nil)

// New returns the tenancy domain. Zero or negative limits fall back to the defaults.
func New(r *tenant.Runner, l api.Limits) *Service {
	d := api.DefaultLimits()
	if l.MaxBusinessesPerAccount < 1 {
		l.MaxBusinessesPerAccount = d.MaxBusinessesPerAccount
	}
	if l.FreePlanMaxOutlets < 1 {
		l.FreePlanMaxOutlets = d.FreePlanMaxOutlets
	}
	return &Service{run: r, limits: l}
}

// SetPlanLimits makes the plan limits of billing (docs/specs/billing.md) decide how many outlets a
// business may have. Without it the config value FreePlanMaxOutlets applies to the free plan.
func (s *Service) SetPlanLimits(l billing.Limits) { s.plans = l }

// outletRoom refuses one more active outlet when the plan has no room. The caller holds the business lock.
func (s *Service) outletRoom(ctx context.Context, tx pgx.Tx, q *store.Queries, businessID uuid.UUID, plan string) error {
	if s.plans != nil {
		return s.plans.Check(ctx, tx, businessID, billing.ResourceOutlet, uuid.Nil)
	}
	if plan != api.PlanFree {
		return nil
	}
	n, err := q.CountActiveOutlets(ctx, businessID)
	if err != nil {
		return err
	}
	if int(n) >= s.limits.FreePlanMaxOutlets {
		return api.ErrOutletLimit
	}
	return nil
}

var outletCode = regexp.MustCompile(`^[A-Z]{2,5}$`)

func account(ctx context.Context) (auth.Principal, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok || p.Kind != auth.KindUser || p.UserID == uuid.Nil {
		return auth.Principal{}, apperr.ErrUnauthenticated
	}
	return p, nil
}

func member(ctx context.Context) (auth.Principal, error) {
	p, err := account(ctx)
	if err != nil {
		return p, err
	}
	if p.BusinessID == uuid.Nil || p.MembershipID == uuid.Nil {
		// The route policy only lets a member of the business through; reaching here is a wiring bug.
		return auth.Principal{}, apperr.ErrUnauthenticated
	}
	return p, nil
}

func text(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }

func nullUUID(id uuid.UUID) uuid.NullUUID { return uuid.NullUUID{UUID: id, Valid: id != uuid.Nil} }

func jsonData(m map[string]any) []byte {
	b, _ := json.Marshal(m) // strings, numbers and uuids only
	return b
}

// validateOutlet checks an outlet the way both the first and the extra outlet are checked. prefix
// is "outlet." for the nested first outlet and empty for the outlet of POST /outlets.
func validateOutlet(e *apperr.Error, o api.OutletInput, prefix string) (*apperr.Error, bool) {
	bad := false
	f := func(name, code, msg string) {
		e, bad = e.WithField(prefix+name, code, msg), true
	}
	if o.ID == uuid.Nil {
		f("id", "required", "Id outlet wajib (UUID).")
	}
	name := strings.TrimSpace(o.Name)
	if name == "" || utf8.RuneCountInString(name) > api.MaxOutletName {
		f("name", "invalid", fmt.Sprintf("Nama outlet wajib, paling panjang %d huruf.", api.MaxOutletName))
	}
	if !outletCode.MatchString(o.Code) {
		f("code", "invalid", "Kode outlet 2 sampai 5 huruf besar, misalnya KMG.")
	}
	if utf8.RuneCountInString(o.Address) > api.MaxAddressLen {
		f("address", "invalid", fmt.Sprintf("Alamat paling panjang %d huruf.", api.MaxAddressLen))
	}
	if utf8.RuneCountInString(o.Phone) > api.MaxPhoneLen {
		f("phone", "invalid", fmt.Sprintf("Nomor telepon paling panjang %d karakter.", api.MaxPhoneLen))
	}
	return e, bad
}

// zone resolves the time zone name: empty is the default, anything the IANA database does not know
// is refused. "Local" is a Go word, not a zone of a business.
func zone(name string) (string, bool) {
	name = strings.TrimSpace(name)
	if name == "" {
		return api.DefaultTimezone, true
	}
	if strings.EqualFold(name, "local") {
		return "", false
	}
	if _, err := time.LoadLocation(name); err != nil {
		return "", false
	}
	return name, true
}

// uniqueOn reports whether err is a unique violation of the named constraint.
func uniqueOn(err error, constraint string) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505" && pg.ConstraintName == constraint
}

// CreateBusiness implements api.Service.
func (s *Service) CreateBusiness(ctx context.Context, in api.CreateBusinessInput) (api.Business, error) {
	p, err := account(ctx)
	if err != nil {
		return api.Business{}, err
	}
	name := strings.TrimSpace(in.Name)
	e, bad := apperr.ErrValidation, false
	if in.ID == uuid.Nil {
		e, bad = e.WithField("id", "required", "Id usaha wajib (UUID)."), true
	}
	if name == "" || utf8.RuneCountInString(name) > api.MaxNameLen {
		e, bad = e.WithField("name", "invalid", fmt.Sprintf("Nama usaha wajib, paling panjang %d huruf.", api.MaxNameLen)), true
	}
	if !api.BusinessTypes[in.BusinessType] {
		e, bad = e.WithField("business_type", "invalid", "Jenis usaha: fnb, retail, service, atau other."), true
	}
	tz, ok := zone(in.Timezone)
	if !ok {
		e, bad = e.WithField("timezone", "invalid", "Zona waktu tidak dikenal. Pakai nama IANA, misalnya Asia/Jakarta."), true
	}
	// Old clients send the whole outlet; the reduced sign-up sends none (or an empty one) and the server fills it.
	in.Outlet.Name = strings.TrimSpace(in.Outlet.Name)
	in.Outlet = firstOutlet(in.Outlet, name, func() uuid.UUID { return uuid.Must(uuid.NewV7()) })
	if in.Outlet.ID != uuid.Nil && in.Outlet.ID == in.ID {
		e, bad = e.WithField("outlet.id", "invalid", "Id outlet tidak boleh sama dengan id usaha."), true
	}
	if e2, b2 := validateOutlet(e, in.Outlet, "outlet."); b2 {
		e, bad = e2, true
	}
	if bad {
		return api.Business{}, e
	}

	preset := api.PresetFor(in.BusinessType)
	defaults := api.PresetDefaultsFor(preset)
	var out api.Business
	err = s.run.TxWithUser(ctx, in.ID, p.UserID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		if err := q.LockUserForBusinessCreate(ctx, p.UserID.String()); err != nil {
			return err
		}
		owned, err := q.CountOwnedBusinesses(ctx, nullUUID(p.UserID))
		if err != nil {
			return err
		}
		if int(owned) >= s.limits.MaxBusinessesPerAccount {
			return api.ErrBusinessLimit.WithDetail("Satu akun bisa punya sampai %d usaha.", s.limits.MaxBusinessesPerAccount)
		}
		fullName, err := q.UserFullName(ctx, p.UserID)
		if err != nil {
			return err
		}
		if err := q.InsertBusiness(ctx, store.InsertBusinessParams{
			ID: in.ID, Name: name, BusinessType: in.BusinessType, Timezone: tz, CreatedBy: p.UserID}); err != nil {
			return err
		}
		if err := q.InsertBusinessSettings(ctx, store.InsertBusinessSettingsParams{
			BusinessID: in.ID, Preset: string(preset),
			OrderTypesEnabled: defaults.OrderTypesEnabled, RequireShift: defaults.RequireShift}); err != nil {
			return err
		}
		if err := q.InsertOutlet(ctx, store.InsertOutletParams{
			ID: in.Outlet.ID, BusinessID: in.ID, Code: in.Outlet.Code, Name: in.Outlet.Name,
			Address: text(strings.TrimSpace(in.Outlet.Address)), Phone: text(strings.TrimSpace(in.Outlet.Phone))}); err != nil {
			return err
		}
		membershipID := uuid.Must(uuid.NewV7())
		if err := q.InsertOwnerMembership(ctx, store.InsertOwnerMembershipParams{
			ID: membershipID, BusinessID: in.ID, UserID: nullUUID(p.UserID), DisplayName: fullName}); err != nil {
			return err
		}
		if err := q.InsertAuditLog(ctx, store.InsertAuditLogParams{
			BusinessID: in.ID, ActorMembershipID: nullUUID(membershipID), ActorUserID: nullUUID(p.UserID),
			Action: EventBusinessCreated, TargetType: text("business"), TargetID: nullUUID(in.ID),
			Data: jsonData(map[string]any{"business_type": in.BusinessType, "preset": string(preset), "outlet_id": in.Outlet.ID})}); err != nil {
			return err
		}
		ev, err := events.New(EventBusinessCreated, in.ID, map[string]any{
			"business_type": in.BusinessType, "preset": string(preset), "outlet_id": in.Outlet.ID})
		if err != nil {
			return err
		}
		ev.ActorID = nullUUID(membershipID)
		if err := events.Publish(ctx, tx, ev); err != nil {
			return err
		}
		out = api.Business{
			ID: in.ID, Name: name, BusinessType: in.BusinessType, Role: string(auth.RoleOwner), Plan: api.PlanFree,
			Preset: preset, Timezone: tz, CreatedAt: time.Now().UTC(),
			Outlet: &api.Outlet{ID: in.Outlet.ID, Name: in.Outlet.Name, Code: in.Outlet.Code,
				Address: textPtr(text(strings.TrimSpace(in.Outlet.Address))), Phone: textPtr(text(strings.TrimSpace(in.Outlet.Phone)))}}
		return nil
	})
	switch {
	case uniqueOn(err, "businesses_pkey"):
		return api.Business{}, api.ErrBusinessExists
	case uniqueOn(err, "outlets_pkey"):
		return api.Business{}, api.ErrOutletExists
	case err != nil:
		return api.Business{}, err
	}
	return out, nil
}

// ListBusinesses implements api.Service.
func (s *Service) ListBusinesses(ctx context.Context) ([]api.Business, error) {
	p, err := account(ctx)
	if err != nil {
		return nil, err
	}
	var rows []store.ListMembershipsOfUserRow
	err = s.run.LookupTx(ctx, tenant.Lookup{UserID: p.UserID}, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		rows, err = store.New(tx).ListMembershipsOfUser(ctx, nullUUID(p.UserID))
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("list businesses: %w", err)
	}
	out := make([]api.Business, 0, len(rows))
	for _, r := range rows {
		b := api.Business{ID: r.ID, Name: r.Name, BusinessType: r.BusinessType, Role: r.Role, Plan: r.Plan, Timezone: r.Timezone}
		// The preset lives in business_settings, which only the business itself can read.
		err := s.run.ReadTx(ctx, r.ID, func(ctx context.Context, tx pgx.Tx) error {
			preset, err := store.New(tx).BusinessPreset(ctx, r.ID)
			if errors.Is(err, pgx.ErrNoRows) {
				b.Preset = api.PresetOther
				return nil
			}
			b.Preset = api.Preset(preset)
			return err
		})
		if err != nil {
			return nil, fmt.Errorf("business preset: %w", err)
		}
		out = append(out, b)
	}
	return out, nil
}

// SetPreset implements api.Service.
func (s *Service) SetPreset(ctx context.Context, preset api.Preset) (api.Preset, error) {
	p, err := member(ctx)
	if err != nil {
		return "", err
	}
	if !preset.Valid() {
		return "", apperr.ErrValidation.WithField("preset", "invalid", "Preset: fnb, retail, service, atau other.")
	}
	err = s.run.Tx(ctx, p.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		cur, err := q.LockSettings(ctx, p.BusinessID)
		if err != nil {
			return err
		}
		if cur == string(preset) {
			return nil // nothing changes, so nothing is announced
		}
		if err := q.UpdatePreset(ctx, store.UpdatePresetParams{BusinessID: p.BusinessID, Preset: string(preset)}); err != nil {
			return err
		}
		// Tablets pull "settings" to learn the preset (core/platform/device_sync.go).
		if err := q.InsertChangeLog(ctx, store.InsertChangeLogParams{
			BusinessID: p.BusinessID, Entity: SettingsEntity, EntityID: p.BusinessID, Op: "upsert"}); err != nil {
			return err
		}
		if err := q.InsertAuditLog(ctx, store.InsertAuditLogParams{
			BusinessID: p.BusinessID, ActorMembershipID: nullUUID(p.MembershipID), ActorUserID: nullUUID(p.UserID),
			Action: "settings.preset_changed", TargetType: text("settings"), TargetID: nullUUID(p.BusinessID),
			Data: jsonData(map[string]any{"from": cur, "to": string(preset)})}); err != nil {
			return err
		}
		ev, err := events.New(EventSettingsChanged, p.BusinessID, map[string]any{"keys": []string{"preset"}})
		if err != nil {
			return err
		}
		ev.ActorID = nullUUID(p.MembershipID)
		return events.Publish(ctx, tx, ev)
	})
	if err != nil {
		return "", err
	}
	return preset, nil
}

// CreateOutlet implements api.Service.
func (s *Service) CreateOutlet(ctx context.Context, in api.OutletInput) (api.Outlet, error) {
	p, err := member(ctx)
	if err != nil {
		return api.Outlet{}, err
	}
	in.Name = strings.TrimSpace(in.Name)
	if e, bad := validateOutlet(apperr.ErrValidation, in, ""); bad {
		return api.Outlet{}, e
	}
	err = s.run.Tx(ctx, p.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		plan, err := q.LockBusiness(ctx, p.BusinessID)
		if err != nil {
			return err
		}
		if err := s.outletRoom(ctx, tx, q, p.BusinessID, plan); err != nil {
			return err
		}
		if err := q.InsertOutlet(ctx, store.InsertOutletParams{
			ID: in.ID, BusinessID: p.BusinessID, Code: in.Code, Name: in.Name,
			Address: text(strings.TrimSpace(in.Address)), Phone: text(strings.TrimSpace(in.Phone))}); err != nil {
			return err
		}
		return q.InsertAuditLog(ctx, store.InsertAuditLogParams{
			BusinessID: p.BusinessID, ActorMembershipID: nullUUID(p.MembershipID), ActorUserID: nullUUID(p.UserID),
			Action: "outlet.created", TargetType: text("outlet"), TargetID: nullUUID(in.ID),
			Data: jsonData(map[string]any{"code": in.Code})})
	})
	switch {
	case uniqueOn(err, "outlets_business_id_code_key"):
		return api.Outlet{}, api.ErrOutletCode
	case uniqueOn(err, "outlets_pkey"):
		return api.Outlet{}, api.ErrOutletExists
	case err != nil:
		return api.Outlet{}, err
	}
	return api.Outlet{ID: in.ID, Name: in.Name, Code: in.Code,
		Address: textPtr(text(strings.TrimSpace(in.Address))), Phone: textPtr(text(strings.TrimSpace(in.Phone)))}, nil
}

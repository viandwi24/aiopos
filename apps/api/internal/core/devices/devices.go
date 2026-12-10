// Package devices implements pairing a tablet with a six-digit code, listing and revoking devices
// (docs/specs/devices.md, CORE-04, docs/architecture/devices-and-printing.md section 3).
//
// Looking a code up before the business is known, and the attempt limit per address, belong to
// platform/auth (FindPairingCode). Everything here runs in the transaction of one business: using
// the code up, the device row, its cash drawer and the audit entry commit together or not at all.
package devices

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
	"pos/api/internal/core/devices/api"
	"pos/api/internal/core/devices/store"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/stream"
	"pos/api/internal/platform/tenant"
)

var exitPINShape = regexp.MustCompile(`^[0-9]{6}$`)

// Service implements api.Service.
type Service struct {
	runner    *tenant.Runner
	auth      *auth.Service
	sync      syncapi.Service
	idle      time.Duration
	plans     billing.Limits // nil: no plan limit on cashier devices
	limits    gaps           // rate limits of the display signals (roles.go)
	roleLimit int            // active devices per non-cashier role per outlet (DEVICE_ROLE_LIMIT)
}

// SetRoleLimit sets the technical cap of devices of one non-cashier role per outlet (default api.MaxPerRolePerOutlet).
func (s *Service) SetRoleLimit(n int) {
	if n > 0 {
		s.roleLimit = n
	}
}

// SetPlanLimits makes the plan limit on cashier devices per outlet (docs/specs/billing.md) apply when
// a pairing code is made and when a device is registered. Devices already paired are never touched.
func (s *Service) SetPlanLimits(l billing.Limits) { s.plans = l }

// DefaultIdleAfter is assumed, to be confirmed (issue #128): three days without a sync.
const DefaultIdleAfter = 3 * 24 * time.Hour

var _ api.Service = (*Service)(nil)

// New returns the devices domain. auth makes and checks the codes and keeps the attempt counters;
// sync holds and releases what a revoked device sends.
func New(r *tenant.Runner, a *auth.Service, sync syncapi.Service) *Service {
	return &Service{runner: r, auth: a, sync: sync, idle: DefaultIdleAfter, roleLimit: api.MaxPerRolePerOutlet}
}

// SetIdleAfter sets how long a device may go without a sync before the list marks it idle
// (DEVICE_IDLE_DAYS). Call it while wiring the server.
func (s *Service) SetIdleAfter(d time.Duration) {
	if d > 0 {
		s.idle = d
	}
}

// IdleAfter implements api.Service.
func (s *Service) IdleAfter() time.Duration { return s.idle }

// idle reports whether an active device has been without a sync for longer than limit.
func idle(now time.Time, limit time.Duration, pairedAt time.Time, push, pull *time.Time, revoked bool) bool {
	if revoked {
		return false
	}
	last := pairedAt
	for _, t := range []*time.Time{push, pull} {
		if t != nil && t.After(last) {
			last = *t
		}
	}
	return now.Sub(last) > limit
}

func actor(ctx context.Context) (auth.Principal, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok || p.Kind != auth.KindUser || p.BusinessID == uuid.Nil {
		// The route policy only lets a member of the business through; reaching here is a wiring bug.
		return auth.Principal{}, apperr.ErrUnauthenticated
	}
	return p, nil
}

func textPtr(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	return &t.String
}

func nullUUID(id uuid.UUID) uuid.NullUUID { return uuid.NullUUID{UUID: id, Valid: id != uuid.Nil} }

func auditData(m map[string]any) []byte {
	b, _ := json.Marshal(m) // string and uuid values only
	return b
}

// CreatePairingCode implements api.Service.
func (s *Service) CreatePairingCode(ctx context.Context, outletID uuid.UUID, role, exitPIN string) (api.PairingCode, error) {
	p, err := actor(ctx)
	if err != nil {
		return api.PairingCode{}, err
	}
	if role == "" {
		role = api.RoleCashier
	}
	if !api.PairableRoles[role] {
		return api.PairingCode{}, apperr.ErrValidation.WithDetail("Peran perangkat tidak dikenal.").
			WithField("role", "unsupported", "Pilih cashier, customer_display, queue_display, atau kiosk.")
	}
	if err := p.Scope.Check(outletID); err != nil {
		return api.PairingCode{}, err
	}
	// A kiosk leaves its mode with a PIN of its own (never a staff PIN: the kiosk holds no staff rows).
	var exitHash pgtype.Text
	if role == api.RoleKiosk {
		if !exitPINShape.MatchString(exitPIN) {
			return api.PairingCode{}, api.ErrExitPin.WithField("exit_pin", "invalid", "Isi 6 angka.")
		}
		h, err := auth.HashPassword(auth.PINArgon, exitPIN)
		if err != nil {
			return api.PairingCode{}, err
		}
		exitHash = pgtype.Text{String: h, Valid: true}
	} else if exitPIN != "" {
		return api.PairingCode{}, api.ErrExitPin.WithField("exit_pin", "not_kiosk", "PIN keluar hanya untuk kios.")
	}
	now := s.auth.Now()
	expires := now.Add(s.auth.PairingTTL())

	// A clash on the hash means another live code has the same six digits: pick another.
	for attempt := 0; attempt < 8; attempt++ {
		code, hash := s.auth.NewPairingCode()
		err := s.runner.Tx(ctx, p.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
			q := store.New(tx)
			if _, err := q.OutletForCodeCreation(ctx, store.OutletForCodeCreationParams{
				OutletID: outletID, BusinessID: p.BusinessID}); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return apperr.ErrNotFound.WithDetail("Outlet tidak ditemukan.")
				}
				return err
			}
			// Say no now, not after the tablet typed the code (register checks again under the outlet lock).
			if s.plans != nil && role == api.RoleCashier { // the plan limit counts tills, not displays (docs/specs/device-roles.md)
				if err := s.plans.Check(ctx, tx, p.BusinessID, billing.ResourceDevice, outletID); err != nil {
					return err
				}
			}
			if err := q.DeleteStalePairingCodes(ctx, now.Add(-24*time.Hour)); err != nil {
				return err
			}
			if role != api.RoleCashier {
				n, err := q.CountRoleDevices(ctx, store.CountRoleDevicesParams{BusinessID: p.BusinessID, OutletID: outletID, Role: role, Now: now})
				if err != nil {
					return err
				}
				if int(n) >= s.roleLimit {
					return api.ErrRoleLimit
				}
			}
			if err := q.InsertPairingCode(ctx, store.InsertPairingCodeParams{
				CodeHash: hash, BusinessID: p.BusinessID, OutletID: outletID, Role: role,
				CreatedBy: p.MembershipID, ExpiresAt: expires, ExitPinHash: exitHash}); err != nil {
				return err
			}
			// The code itself is never written anywhere, not even to the audit log.
			return q.InsertDeviceAudit(ctx, store.InsertDeviceAuditParams{
				BusinessID: p.BusinessID, ActorMembershipID: nullUUID(p.MembershipID), ActorUserID: nullUUID(p.UserID),
				Action: "device.pairing_code.create", Data: auditData(map[string]any{"outlet_id": outletID, "role": role})})
		})
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			continue
		}
		if err != nil {
			return api.PairingCode{}, err
		}
		return api.PairingCode{Code: code, ExpiresAt: expires}, nil
	}
	return api.PairingCode{}, apperr.ErrUnavailable.WithDetail("Kode pasang belum bisa dibuat. Coba lagi sebentar.")
}

// Pair implements api.Service.
func (s *Service) Pair(ctx context.Context, ip string, in api.PairInput) (api.Paired, error) {
	name := strings.TrimSpace(in.Name)
	if err := validatePair(in, name); err != nil {
		return api.Paired{}, err
	}
	target, err := s.auth.FindPairingCode(ctx, ip, in.Code)
	if err != nil {
		return api.Paired{}, err
	}

	var out api.Paired
	err = s.runner.Tx(ctx, target.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		now := s.auth.Now()
		deviceID := uuid.Must(uuid.NewV7())

		outlet, err := q.LockOutlet(ctx, store.LockOutletParams{OutletID: target.OutletID, BusinessID: target.BusinessID})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return auth.ErrPairingInvalid // the outlet was archived after the code was made
			}
			return err
		}
		used, err := q.ConsumePairingCode(ctx, store.ConsumePairingCodeParams{
			CodeHash: s.auth.PairingCodeHash(in.Code), BusinessID: target.BusinessID, Now: now, DeviceID: uuid.NullUUID{UUID: deviceID, Valid: true}})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return auth.ErrPairingUsed // taken by another tablet since the lookup
			}
			return err
		}
		paired, err := s.register(ctx, q, registration{
			BusinessID: target.BusinessID, OutletID: target.OutletID, OutletCode: outlet.Code, DeviceID: deviceID,
			Role: used.Role, ExitPinHash: used.ExitPinHash.String, Platform: in.Platform, Name: name, AppVersion: in.AppVersion, PairedBy: used.CreatedBy, Now: now, Tx: tx})
		if err != nil {
			return err
		}
		out = paired
		return nil
	})
	if err != nil {
		if errors.Is(err, auth.ErrPairingUsed) || errors.Is(err, auth.ErrPairingInvalid) {
			if rerr := s.auth.RecordPairingFailure(ctx, ip); rerr != nil {
				return api.Paired{}, rerr
			}
		}
		return api.Paired{}, err
	}
	return out, nil
}

// Enroll implements api.Service.
func (s *Service) Enroll(ctx context.Context, in api.EnrollInput) (api.Paired, error) {
	p, err := actor(ctx)
	if err != nil {
		return api.Paired{}, err
	}
	name := strings.TrimSpace(in.Name)
	if err := validatePair(api.PairInput{Platform: in.Platform, Name: in.Name, AppVersion: in.AppVersion}, name); err != nil {
		return api.Paired{}, err
	}
	// The same outlet rule as making a pairing code: a manager limited to other outlets cannot
	// enrol a tablet here, and an outlet of another business does not exist for this caller.
	if err := p.Scope.Check(in.OutletID); err != nil {
		return api.Paired{}, err
	}
	var out api.Paired
	err = s.runner.Tx(ctx, p.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		if _, err := q.OutletForCodeCreation(ctx, store.OutletForCodeCreationParams{
			OutletID: in.OutletID, BusinessID: p.BusinessID}); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return apperr.ErrNotFound.WithDetail("Outlet tidak ditemukan atau bukan milikmu.")
			}
			return err
		}
		outlet, err := q.LockOutlet(ctx, store.LockOutletParams{OutletID: in.OutletID, BusinessID: p.BusinessID})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return apperr.ErrNotFound.WithDetail("Outlet tidak ditemukan atau bukan milikmu.")
			}
			return err
		}
		active, err := q.CountActiveDevicesInOutlet(ctx, in.OutletID)
		if err != nil {
			return err
		}
		if active > 0 {
			return api.ErrEnrollNotFirst
		}
		paired, err := s.register(ctx, q, registration{
			BusinessID: p.BusinessID, OutletID: in.OutletID, OutletCode: outlet.Code, DeviceID: uuid.Must(uuid.NewV7()),
			Role: api.RoleCashier, Platform: in.Platform, Name: name, AppVersion: in.AppVersion,
			PairedBy: p.MembershipID, Now: s.auth.Now(), SelfEnrolled: true, Tx: tx})
		if err != nil {
			return err
		}
		out = paired
		return nil
	})
	if err != nil {
		return api.Paired{}, err
	}
	return out, nil
}

// registration is everything needed to put a device into an outlet, however the device got here.
type registration struct {
	BusinessID uuid.UUID
	OutletID   uuid.UUID
	OutletCode string
	DeviceID   uuid.UUID
	Role       string
	Platform   string
	Name       string
	AppVersion string
	PairedBy   uuid.UUID // membership that made the code, or the owner who enrolled the tablet
	Now        time.Time
	// ExitPinHash is the exit PIN hash of a kiosk code, handed to the new device.
	ExitPinHash string
	// SelfEnrolled marks the tablet of the person who just created the business (US-013).
	SelfEnrolled bool
	// Tx is the open transaction, for the plan limit check.
	Tx pgx.Tx
}

// register takes the next short code (K1, K2, ...) of the outlet, inserts the device with a fresh
// token and its cash drawer, and writes the audit entries. The caller holds the outlet lock
// (LockOutlet) and is inside the transaction of the business.
func (s *Service) register(ctx context.Context, q *store.Queries, r registration) (api.Paired, error) {
	if s.plans != nil && r.Role == api.RoleCashier {
		if err := s.plans.Check(ctx, r.Tx, r.BusinessID, billing.ResourceDevice, r.OutletID); err != nil {
			return api.Paired{}, err
		}
	}
	n, err := q.NextDeviceNumber(ctx, r.OutletID)
	if err != nil {
		return api.Paired{}, err
	}
	if n > api.MaxPerOutlet {
		return api.Paired{}, api.ErrDeviceLimit
	}
	code := fmt.Sprintf("K%d", n)
	token, hash := auth.NewDeviceToken()
	version := pgtype.Text{String: strings.TrimSpace(r.AppVersion)}
	version.Valid = version.String != ""
	if err := q.InsertDevice(ctx, store.InsertDeviceParams{
		ID: r.DeviceID, BusinessID: r.BusinessID, OutletID: r.OutletID, Code: code, Name: r.Name,
		Role: r.Role, Platform: r.Platform, AppVersion: version, TokenHash: hash,
		PairedBy: r.PairedBy, PairedAt: r.Now}); err != nil {
		return api.Paired{}, err
	}
	// Only a cashier device has a till; a display or a kiosk never opens a shift.
	var drawer uuid.UUID
	if r.Role == api.RoleCashier {
		drawer, err = q.InsertCashDrawer(ctx, store.InsertCashDrawerParams{
			ID: uuid.Must(uuid.NewV7()), BusinessID: r.BusinessID, OutletID: r.OutletID,
			Name: "Laci " + code, DeviceID: uuid.NullUUID{UUID: r.DeviceID, Valid: true}})
		if err != nil {
			return api.Paired{}, err
		}
	}
	// A tablet of the same name, role and platform is already active in this outlet: probably the
	// same tablet installed again, and what the old one held locally may be gone (issue #128).
	// The list shows it on the old device; the audit entry keeps the moment it was noticed.
	old, err := q.ReinstallCandidates(ctx, store.ReinstallCandidatesParams{
		BusinessID: r.BusinessID, OutletID: r.OutletID, Role: r.Role, Platform: r.Platform, Name: r.Name, NewDeviceID: r.DeviceID})
	if err != nil {
		return api.Paired{}, err
	}
	if len(old) > 0 {
		replaced := make([]map[string]any, 0, len(old))
		for _, o := range old {
			replaced = append(replaced, map[string]any{"device_id": o.ID, "code": o.Code, "pending_mutations": o.PendingMutations})
		}
		if err := q.InsertDeviceAudit(ctx, store.InsertDeviceAuditParams{
			BusinessID: r.BusinessID, ActorMembershipID: nullUUID(r.PairedBy), DeviceID: nullUUID(r.DeviceID),
			Action: "device.reinstall_suspected", TargetID: nullUUID(r.DeviceID),
			Data: auditData(map[string]any{"code": code, "outlet_id": r.OutletID, "replaces": replaced})}); err != nil {
			return api.Paired{}, err
		}
	}
	data := map[string]any{"code": code, "outlet_id": r.OutletID, "platform": r.Platform, "role": r.Role}
	if r.SelfEnrolled {
		data["self_enrolled"] = true
	}
	if err := q.InsertDeviceAudit(ctx, store.InsertDeviceAuditParams{
		BusinessID: r.BusinessID, ActorMembershipID: nullUUID(r.PairedBy), DeviceID: nullUUID(r.DeviceID),
		Action: "device.pair", TargetID: nullUUID(r.DeviceID), Data: auditData(data)}); err != nil {
		return api.Paired{}, err
	}
	return api.Paired{DeviceID: r.DeviceID, DeviceCode: code, Token: token, BusinessID: r.BusinessID,
		OutletID: r.OutletID, OutletCode: r.OutletCode, Role: r.Role, CashDrawerID: drawer, ExitPinHash: r.ExitPinHash}, nil
}

func validatePair(in api.PairInput, name string) error {
	e := apperr.ErrValidation
	bad := false
	if !api.Platforms[in.Platform] {
		e, bad = e.WithField("platform", "invalid", "Platform tidak dikenal."), true
	}
	if name == "" || utf8.RuneCountInString(name) > api.MaxNameLen {
		e, bad = e.WithField("name", "invalid", fmt.Sprintf("Nama perangkat wajib, paling panjang %d huruf.", api.MaxNameLen)), true
	}
	if utf8.RuneCountInString(in.AppVersion) > api.MaxVersionLen {
		e, bad = e.WithField("app_version", "invalid", "Versi aplikasi terlalu panjang."), true
	}
	if !bad {
		return nil
	}
	return e
}

func replacedBy(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

// List implements api.Service.
func (s *Service) List(ctx context.Context, outletID *uuid.UUID) ([]api.Device, error) {
	p, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	// One outlet must be in scope; without one, only the outlets in scope are listed.
	scope, err := p.Scope.Filter(outletID)
	if err != nil {
		return nil, err
	}
	var out []api.Device
	now := s.auth.Now()
	err = s.runner.ReadTx(ctx, p.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
		arg := store.ListDevicesParams{BusinessID: p.BusinessID, OutletIds: scope}
		rows, err := store.New(tx).ListDevices(ctx, arg)
		if err != nil {
			return err
		}
		out = make([]api.Device, 0, len(rows))
		for _, r := range rows {
			out = append(out, api.Device{
				ID: r.ID, OutletID: r.OutletID, Code: r.Code, Name: r.Name, Role: r.Role, Platform: r.Platform,
				AppVersion: textPtr(r.AppVersion), PairedAt: r.PairedAt, LastSeenAt: r.LastSeenAt,
				LastPushAt: r.LastPushAt, LastPullAt: r.LastPullAt,
				Idle:             idle(now, s.idle, r.PairedAt, r.LastPushAt, r.LastPullAt, r.RevokedAt != nil),
				ReplacedBy:       replacedBy(r.ReplacedByDeviceID),
				PendingMutations: int(r.PendingMutations), HeldMutations: int(r.HeldMutations), RevokedAt: r.RevokedAt})
		}
		return nil
	})
	return out, err
}

// Revoke implements api.Service.
func (s *Service) Revoke(ctx context.Context, id uuid.UUID, rejectHeld bool) error {
	p, err := actor(ctx)
	if err != nil {
		return err
	}
	err = s.runner.Tx(ctx, p.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		outlet, err := q.DeviceOutlet(ctx, store.DeviceOutletParams{ID: id, BusinessID: p.BusinessID})
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.ErrNotFound.WithDetail("Perangkat tidak ditemukan.")
		}
		if err != nil {
			return err
		}
		if err := p.Scope.Check(outlet); err != nil {
			return err
		}
		row, err := q.RevokeDevice(ctx, store.RevokeDeviceParams{ID: id, BusinessID: p.BusinessID, Now: s.auth.Now()})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // revoked already: the second is fine, and leaves no new audit entry
		}
		if err != nil {
			return err
		}
		// Open streams of the device end when the revoke commits (a display must stop getting carts at once).
		if err := stream.Notify(ctx, tx, stream.Event{Type: stream.TypeDeviceRevoked, BusinessID: p.BusinessID, OutletID: &outlet, DeviceID: &id}); err != nil {
			return err
		}
		return q.InsertDeviceAudit(ctx, store.InsertDeviceAuditParams{
			BusinessID: p.BusinessID, ActorMembershipID: nullUUID(p.MembershipID), ActorUserID: nullUUID(p.UserID),
			Action: "device.revoke", TargetID: nullUUID(id),
			Data: auditData(map[string]any{"code": row.Code, "outlet_id": row.OutletID})})
	})
	if err != nil || !rejectHeld {
		return err
	}
	// A separate step: the device is already cut off, and deciding on held data may be repeated.
	// One batch only: what is left stays held (held_mutations of the device) for Resolve.
	_, err = s.resolve(ctx, p, id, false, nil)
	return err
}

// ListHeld implements api.Service.
func (s *Service) ListHeld(ctx context.Context, id uuid.UUID, after *uuid.UUID, limit int) (api.HeldPage, error) {
	p, err := actor(ctx)
	if err != nil {
		return api.HeldPage{}, err
	}
	d, err := s.syncDevice(ctx, p, id)
	if err != nil {
		return api.HeldPage{}, err
	}
	return s.sync.ListHeld(ctx, d, after, limit)
}

// Resolve implements api.Service.
func (s *Service) Resolve(ctx context.Context, id uuid.UUID, accept bool, ids []uuid.UUID) (api.Resolved, error) {
	p, err := actor(ctx)
	if err != nil {
		return api.Resolved{}, err
	}
	return s.resolve(ctx, p, id, accept, ids)
}

// syncDevice finds the device in the caller's business (another business's id is simply not found)
// and checks that its outlet is in the caller's scope.
func (s *Service) syncDevice(ctx context.Context, p auth.Principal, id uuid.UUID) (syncapi.Device, error) {
	var outlet uuid.UUID
	err := s.runner.ReadTx(ctx, p.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		outlet, err = store.New(tx).DeviceOutlet(ctx, store.DeviceOutletParams{ID: id, BusinessID: p.BusinessID})
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return syncapi.Device{}, apperr.ErrNotFound.WithDetail("Perangkat tidak ditemukan.")
	}
	if err != nil {
		return syncapi.Device{}, err
	}
	if err := p.Scope.Check(outlet); err != nil {
		return syncapi.Device{}, err
	}
	return syncapi.Device{BusinessID: p.BusinessID, OutletID: outlet, ID: id, Role: syncapi.RoleCashier}, nil
}

func (s *Service) resolve(ctx context.Context, p auth.Principal, id uuid.UUID, accept bool, ids []uuid.UUID) (api.Resolved, error) {
	d, err := s.syncDevice(ctx, p, id)
	if err != nil {
		return api.Resolved{}, err
	}
	out, err := s.sync.ResolveHeld(ctx, d, ids, accept, p.MembershipID)
	if err != nil {
		return api.Resolved{}, err
	}
	results := out.Results
	// One audit entry for what really changed now; a repeat that decides nothing leaves none.
	var decided []string
	for _, r := range results {
		if r.Outcome != syncapi.Duplicate && r.Outcome != syncapi.Retry && r.Code != "not_held" {
			decided = append(decided, r.MutationID.String())
		}
	}
	if len(decided) == 0 {
		return out, nil
	}
	action := "device.held.reject"
	if accept {
		action = "device.held.accept"
	}
	err = s.runner.Tx(ctx, p.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
		return store.New(tx).InsertDeviceAudit(ctx, store.InsertDeviceAuditParams{
			BusinessID: p.BusinessID, ActorMembershipID: nullUUID(p.MembershipID), ActorUserID: nullUUID(p.UserID),
			Action: action, TargetID: nullUUID(id),
			Data: auditData(map[string]any{"mutation_ids": decided, "count": len(decided)})})
	})
	return out, err
}

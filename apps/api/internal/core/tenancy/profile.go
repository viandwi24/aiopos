package tenancy

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/tenancy/api"
	"pos/api/internal/core/tenancy/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/events"
)

// Renaming the business, changing its time zone, editing and archiving outlets (docs/specs/tenancy.md,
// CORE-01 rule 4, CORE-03). Each change that a tablet shows (business name and outlet header on the
// receipt, the time zone) writes change_log entity "settings" in the same transaction, like the preset.

// fieldChange is one changed field of an audit entry.
type fieldChange struct {
	Field string `json:"field"`
	From  any    `json:"from"`
	To    any    `json:"to"`
}

func textPtr(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	return &t.String
}

func (s *Service) announce(ctx context.Context, tx pgx.Tx, p auth.Principal, keys []string) error {
	q := store.New(tx)
	if err := q.InsertChangeLog(ctx, store.InsertChangeLogParams{
		BusinessID: p.BusinessID, Entity: SettingsEntity, EntityID: p.BusinessID, Op: "upsert"}); err != nil {
		return err
	}
	ev, err := events.New(EventSettingsChanged, p.BusinessID, map[string]any{"keys": keys})
	if err != nil {
		return err
	}
	ev.ActorID = nullUUID(p.MembershipID)
	return events.Publish(ctx, tx, ev)
}

func (s *Service) audit(ctx context.Context, q *store.Queries, p auth.Principal, action, targetType string, target uuid.UUID, data map[string]any) error {
	return q.InsertAuditLog(ctx, store.InsertAuditLogParams{
		BusinessID: p.BusinessID, ActorMembershipID: nullUUID(p.MembershipID), ActorUserID: nullUUID(p.UserID),
		Action: action, TargetType: text(targetType), TargetID: nullUUID(target), Data: jsonData(data)})
}

// UpdateBusiness implements api.Service.
func (s *Service) UpdateBusiness(ctx context.Context, in api.BusinessPatch) (api.Business, error) {
	p, err := member(ctx)
	if err != nil {
		return api.Business{}, err
	}
	e, bad := apperr.ErrValidation, false
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		in.Name = &n
		if n == "" || utf8.RuneCountInString(n) > api.MaxNameLen {
			e, bad = e.WithField("name", "invalid", fmt.Sprintf("Nama usaha wajib, paling panjang %d huruf.", api.MaxNameLen)), true
		}
	}
	if in.Timezone != nil {
		tz, ok := zone(*in.Timezone)
		if !ok || strings.TrimSpace(*in.Timezone) == "" {
			e, bad = e.WithField("timezone", "invalid", "Zona waktu tidak dikenal. Pakai nama IANA, misalnya Asia/Jakarta."), true
		}
		in.Timezone = &tz
	}
	if bad {
		return api.Business{}, e
	}
	var out api.Business
	err = s.run.Tx(ctx, p.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		cur, err := q.LockBusinessProfile(ctx, p.BusinessID)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.ErrNotFound.WithDetail("Usaha tidak ditemukan.")
		}
		if err != nil {
			return err
		}
		next := cur
		if in.Name != nil {
			next.Name = *in.Name
		}
		if in.Timezone != nil {
			next.Timezone = *in.Timezone
		}
		preset, err := q.BusinessPreset(ctx, p.BusinessID)
		if errors.Is(err, pgx.ErrNoRows) {
			preset, err = string(api.PresetOther), nil
		}
		if err != nil {
			return err
		}
		out = api.Business{ID: p.BusinessID, Name: next.Name, BusinessType: next.BusinessType, Role: string(p.Role),
			Plan: next.Plan, Preset: api.Preset(preset), Timezone: next.Timezone}

		var changes []fieldChange
		var keys []string
		if next.Name != cur.Name {
			changes = append(changes, fieldChange{"name", cur.Name, next.Name})
			keys = append(keys, "business_name")
		}
		if next.Timezone != cur.Timezone {
			changes = append(changes, fieldChange{"timezone", cur.Timezone, next.Timezone})
			keys = append(keys, "timezone")
		}
		if len(changes) == 0 {
			return nil // nothing changes, so nothing is written or announced
		}
		if err := q.UpdateBusinessProfile(ctx, store.UpdateBusinessProfileParams{
			BusinessID: p.BusinessID, Name: next.Name, Timezone: next.Timezone}); err != nil {
			return err
		}
		if err := s.audit(ctx, q, p, "business.updated", "business", p.BusinessID, map[string]any{"changes": changes}); err != nil {
			return err
		}
		return s.announce(ctx, tx, p, keys)
	})
	if err != nil {
		return api.Business{}, err
	}
	return out, nil
}

func outletOf(r store.LockOutletRowRow) api.Outlet {
	return api.Outlet{ID: r.ID, Name: r.Name, Code: r.Code, Address: textPtr(r.Address), Phone: textPtr(r.Phone), ArchivedAt: r.ArchivedAt}
}

// lockOutlet finds an outlet of the business of p and locks it; another business's is not found.
func lockOutlet(ctx context.Context, q *store.Queries, p auth.Principal, id uuid.UUID) (store.LockOutletRowRow, error) {
	if err := p.Scope.Check(id); err != nil {
		return store.LockOutletRowRow{}, err
	}
	r, err := q.LockOutletRow(ctx, store.LockOutletRowParams{BusinessID: p.BusinessID, OutletID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return r, api.ErrOutletNotFound
	}
	return r, err
}

// UpdateOutlet implements api.Service.
func (s *Service) UpdateOutlet(ctx context.Context, id uuid.UUID, in api.OutletPatch) (api.Outlet, error) {
	p, err := member(ctx)
	if err != nil {
		return api.Outlet{}, err
	}
	e, bad := apperr.ErrValidation, false
	f := func(name, msg string) { e, bad = e.WithField(name, "invalid", msg), true }
	trim := func(v *string) *string {
		if v == nil {
			return nil
		}
		t := strings.TrimSpace(*v)
		return &t
	}
	in.Name, in.Address, in.Phone = trim(in.Name), trim(in.Address), trim(in.Phone)
	if in.Name != nil && (*in.Name == "" || utf8.RuneCountInString(*in.Name) > api.MaxOutletName) {
		f("name", fmt.Sprintf("Nama outlet wajib, paling panjang %d huruf.", api.MaxOutletName))
	}
	if in.Address != nil && utf8.RuneCountInString(*in.Address) > api.MaxAddressLen {
		f("address", fmt.Sprintf("Alamat paling panjang %d huruf.", api.MaxAddressLen))
	}
	if in.Phone != nil && utf8.RuneCountInString(*in.Phone) > api.MaxPhoneLen {
		f("phone", fmt.Sprintf("Nomor telepon paling panjang %d karakter.", api.MaxPhoneLen))
	}
	if bad {
		return api.Outlet{}, e
	}
	var out api.Outlet
	err = s.run.Tx(ctx, p.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		cur, err := lockOutlet(ctx, q, p, id)
		if err != nil {
			return err
		}
		if cur.ArchivedAt != nil {
			return api.ErrOutletArchived
		}
		next := cur
		if in.Name != nil {
			next.Name = *in.Name
		}
		if in.Address != nil {
			next.Address = text(*in.Address)
		}
		if in.Phone != nil {
			next.Phone = text(*in.Phone)
		}
		out = outletOf(next)
		var changes []fieldChange
		if next.Name != cur.Name {
			changes = append(changes, fieldChange{"name", cur.Name, next.Name})
		}
		if next.Address != cur.Address {
			changes = append(changes, fieldChange{"address", textPtr(cur.Address), textPtr(next.Address)})
		}
		if next.Phone != cur.Phone {
			changes = append(changes, fieldChange{"phone", textPtr(cur.Phone), textPtr(next.Phone)})
		}
		if len(changes) == 0 {
			return nil
		}
		if err := q.UpdateOutletProfile(ctx, store.UpdateOutletProfileParams{
			BusinessID: p.BusinessID, OutletID: id, Name: next.Name, Address: next.Address, Phone: next.Phone}); err != nil {
			return err
		}
		if err := s.audit(ctx, q, p, "outlet.updated", "outlet", id, map[string]any{"code": cur.Code, "changes": changes}); err != nil {
			return err
		}
		return s.announce(ctx, tx, p, []string{"outlet"})
	})
	if err != nil {
		return api.Outlet{}, err
	}
	return out, nil
}

// ArchiveOutlet implements api.Service.
func (s *Service) ArchiveOutlet(ctx context.Context, id uuid.UUID) (api.Outlet, error) {
	p, err := member(ctx)
	if err != nil {
		return api.Outlet{}, err
	}
	var out api.Outlet
	err = s.run.Tx(ctx, p.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		// The business row first, like CreateOutlet: two archives at once cannot leave no outlet.
		if _, err := q.LockBusiness(ctx, p.BusinessID); err != nil {
			return err
		}
		cur, err := lockOutlet(ctx, q, p, id)
		if err != nil {
			return err
		}
		out = outletOf(cur)
		if cur.ArchivedAt != nil {
			return nil // archived already: the same answer, nothing written
		}
		n, err := q.CountActiveOutlets(ctx, p.BusinessID)
		if err != nil {
			return err
		}
		if n <= 1 {
			return api.ErrOutletLastActive
		}
		now := time.Now().UTC()
		if err := q.SetOutletArchived(ctx, store.SetOutletArchivedParams{BusinessID: p.BusinessID, OutletID: id, ArchivedAt: &now}); err != nil {
			return err
		}
		out.ArchivedAt = &now
		revoked, err := q.RevokeOutletDevices(ctx, store.RevokeOutletDevicesParams{BusinessID: p.BusinessID, OutletID: id, Now: now})
		if err != nil {
			return err
		}
		codes := make([]string, 0, len(revoked))
		for _, d := range revoked {
			codes = append(codes, d.Code)
			if err := s.audit(ctx, q, p, "device.revoke", "device", d.ID,
				map[string]any{"code": d.Code, "outlet_id": id, "reason": "outlet_archived"}); err != nil {
				return err
			}
		}
		return s.audit(ctx, q, p, "outlet.archived", "outlet", id, map[string]any{"code": cur.Code, "revoked_devices": codes})
	})
	if err != nil {
		return api.Outlet{}, err
	}
	return out, nil
}

// RestoreOutlet implements api.Service.
func (s *Service) RestoreOutlet(ctx context.Context, id uuid.UUID) (api.Outlet, error) {
	p, err := member(ctx)
	if err != nil {
		return api.Outlet{}, err
	}
	var out api.Outlet
	err = s.run.Tx(ctx, p.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		plan, err := q.LockBusiness(ctx, p.BusinessID)
		if err != nil {
			return err
		}
		cur, err := lockOutlet(ctx, q, p, id)
		if err != nil {
			return err
		}
		out = outletOf(cur)
		if cur.ArchivedAt == nil {
			return nil // active already
		}
		if err := s.outletRoom(ctx, tx, q, p.BusinessID, plan); err != nil {
			return err
		}
		if err := q.SetOutletArchived(ctx, store.SetOutletArchivedParams{BusinessID: p.BusinessID, OutletID: id}); err != nil {
			return err
		}
		out.ArchivedAt = nil
		return s.audit(ctx, q, p, "outlet.restored", "outlet", id, map[string]any{"code": cur.Code})
	})
	if err != nil {
		return api.Outlet{}, err
	}
	return out, nil
}

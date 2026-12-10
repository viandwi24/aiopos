package sales

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/sales/api"
	"pos/api/internal/core/sales/store"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/tenant"
)

// Audit actions of the ready-made discount admin (PAR-02).
const (
	AuditPresetCreated   = "discount.preset_created"
	AuditPresetUpdated   = "discount.preset_updated"
	AuditPresetArchived  = "discount.preset_archived"
	AuditPresetReordered = "discount.preset_reordered"
)

// PresetService implements api.Presets. A preset only pre-fills a normal discount on the tablet; nothing here
// computes an amount of money and the sale check (checkDiscounts) never reads these rows.
type PresetService struct {
	run *tenant.Runner
}

var _ api.Presets = (*PresetService)(nil)

// NewPresets returns the ready-made discount service.
func NewPresets(run *tenant.Runner) *PresetService { return &PresetService{run: run} }

func presetFromRow(id uuid.UUID, name, kind string, value int64, scope string, enabled bool, sort int32) api.Preset {
	return api.Preset{ID: id, Name: name, Kind: kind, Value: value, Scope: scope, Enabled: enabled, Sort: sort}
}

func lockedPresets(ctx context.Context, q *store.Queries, businessID uuid.UUID) ([]api.Preset, error) {
	rows, err := q.ListDiscountPresetsForUpdate(ctx, businessID)
	if err != nil {
		return nil, fmt.Errorf("lock discount presets: %w", err)
	}
	out := make([]api.Preset, 0, len(rows))
	for _, r := range rows {
		out = append(out, presetFromRow(r.ID, r.Name, r.Kind, r.Value, r.Scope, r.Enabled, r.Sort))
	}
	return out, nil
}

// List implements api.Presets.
func (s *PresetService) List(ctx context.Context, businessID uuid.UUID) ([]api.Preset, error) {
	var out []api.Preset
	err := s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := store.New(tx).ListDiscountPresets(ctx, businessID)
		if err != nil {
			return fmt.Errorf("list discount presets: %w", err)
		}
		out = make([]api.Preset, 0, len(rows))
		for _, r := range rows {
			out = append(out, presetFromRow(r.ID, r.Name, r.Kind, r.Value, r.Scope, r.Enabled, r.Sort))
		}
		return nil
	})
	return out, err
}

// Create implements api.Presets.
func (s *PresetService) Create(ctx context.Context, businessID uuid.UUID, in api.PresetInput, by api.PresetActor) (api.Preset, error) {
	name, err := checkPresetName(in.Name)
	if err != nil {
		return api.Preset{}, err
	}
	scope := in.Scope
	if scope == "" {
		scope = api.PresetScopeBoth
	}
	if err := checkPresetValue(in.Kind, in.Value, scope); err != nil {
		return api.Preset{}, err
	}
	var out api.Preset
	err = s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		cur, err := lockedPresets(ctx, q, businessID)
		if err != nil {
			return err
		}
		if len(cur) >= api.MaxPresets {
			return api.ErrPresetLimit.WithDetail("Paling banyak %d diskon siap pakai.", api.MaxPresets)
		}
		var sort int32
		for _, p := range cur {
			if strings.EqualFold(p.Name, name) {
				return api.ErrPresetNameTaken.WithField("name", "taken", "Nama ini sudah dipakai diskon lain.")
			}
			sort = max(sort, p.Sort+1)
		}
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		n, err := q.InsertDiscountPreset(ctx, store.InsertDiscountPresetParams{
			ID: id, BusinessID: businessID, Name: name, Kind: in.Kind, Value: in.Value, Scope: scope, Sort: sort,
		})
		if err != nil {
			if isUniqueViolation(err) {
				return api.ErrPresetNameTaken.WithField("name", "taken", "Nama ini sudah dipakai diskon lain.")
			}
			return fmt.Errorf("insert discount preset: %w", err)
		}
		if n == 0 {
			return apperr.ErrConflict.WithDetail("Diskon siap pakai baru saja dibuat; muat ulang lalu coba lagi.")
		}
		out = presetFromRow(id, name, in.Kind, in.Value, scope, true, sort)
		return recordPreset(ctx, q, businessID, by, AuditPresetCreated, []api.Preset{out},
			map[string]any{"name": name, "kind": in.Kind, "value": in.Value, "scope": scope})
	})
	return out, err
}

// Update implements api.Presets.
func (s *PresetService) Update(ctx context.Context, businessID, id uuid.UUID, patch api.PresetPatch, by api.PresetActor) (api.Preset, error) {
	if patch.Name != nil {
		n, err := checkPresetName(*patch.Name)
		if err != nil {
			return api.Preset{}, err
		}
		patch.Name = &n
	}
	var out api.Preset
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		cur, err := lockedPresets(ctx, q, businessID)
		if err != nil {
			return err
		}
		at := -1
		for i, p := range cur {
			if p.ID == id {
				at = i
			}
		}
		if at < 0 {
			return api.ErrPresetNotFound
		}
		was := cur[at]
		next := was
		if patch.Name != nil {
			next.Name = *patch.Name
		}
		if patch.Kind != nil {
			next.Kind = *patch.Kind
		}
		if patch.Value != nil {
			next.Value = *patch.Value
		}
		if patch.Scope != nil {
			next.Scope = *patch.Scope
		}
		if patch.Enabled != nil {
			next.Enabled = *patch.Enabled
		}
		out = next
		if next == was {
			return nil // nothing changed: no change_log, no audit
		}
		if err := checkPresetValue(next.Kind, next.Value, next.Scope); err != nil {
			return err
		}
		for _, p := range cur {
			if p.ID != id && strings.EqualFold(p.Name, next.Name) {
				return api.ErrPresetNameTaken.WithField("name", "taken", "Nama ini sudah dipakai diskon lain.")
			}
		}
		if err := q.UpdateDiscountPreset(ctx, store.UpdateDiscountPresetParams{
			Name: next.Name, Kind: next.Kind, Value: next.Value, Scope: next.Scope, Enabled: next.Enabled, Sort: next.Sort,
			BusinessID: businessID, ID: id,
		}); err != nil {
			if isUniqueViolation(err) {
				return api.ErrPresetNameTaken.WithField("name", "taken", "Nama ini sudah dipakai diskon lain.")
			}
			return fmt.Errorf("update discount preset %s: %w", id, err)
		}
		return recordPreset(ctx, q, businessID, by, AuditPresetUpdated, []api.Preset{next}, map[string]any{
			"from": presetData(was), "to": presetData(next),
		})
	})
	return out, err
}

// Archive implements api.Presets. Nothing is deleted: the row stays, retired.
func (s *PresetService) Archive(ctx context.Context, businessID, id uuid.UUID, by api.PresetActor) (api.Preset, error) {
	var out api.Preset
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		cur, err := lockedPresets(ctx, q, businessID)
		if err != nil {
			return err
		}
		for _, p := range cur {
			if p.ID == id {
				out = p
			}
		}
		if out.ID == uuid.Nil {
			return api.ErrPresetNotFound
		}
		if err := q.ArchiveDiscountPreset(ctx, store.ArchiveDiscountPresetParams{BusinessID: businessID, ID: id}); err != nil {
			return fmt.Errorf("archive discount preset %s: %w", id, err)
		}
		out.Enabled = false
		return recordPreset(ctx, q, businessID, by, AuditPresetArchived, []api.Preset{out}, map[string]any{"name": out.Name})
	})
	return out, err
}

// Reorder implements api.Presets.
func (s *PresetService) Reorder(ctx context.Context, businessID uuid.UUID, ids []uuid.UUID, by api.PresetActor) ([]api.Preset, error) {
	var out []api.Preset
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		cur, err := lockedPresets(ctx, q, businessID)
		if err != nil {
			return err
		}
		byID := make(map[uuid.UUID]api.Preset, len(cur))
		for _, p := range cur {
			byID[p.ID] = p
		}
		if len(ids) != len(cur) {
			return api.ErrPresetOrderMismatch
		}
		seen := map[uuid.UUID]bool{}
		out = make([]api.Preset, 0, len(ids))
		var changed []api.Preset
		for i, id := range ids {
			p, ok := byID[id]
			if !ok || seen[id] {
				return api.ErrPresetOrderMismatch
			}
			seen[id] = true
			if p.Sort != int32(i) {
				p.Sort = int32(i)
				if err := q.UpdateDiscountPreset(ctx, store.UpdateDiscountPresetParams{
					Name: p.Name, Kind: p.Kind, Value: p.Value, Scope: p.Scope, Enabled: p.Enabled, Sort: p.Sort,
					BusinessID: businessID, ID: id,
				}); err != nil {
					return fmt.Errorf("reorder discount preset %s: %w", id, err)
				}
				changed = append(changed, p)
			}
			out = append(out, p)
		}
		if len(changed) == 0 {
			return nil
		}
		return recordPreset(ctx, q, businessID, by, AuditPresetReordered, changed, map[string]any{"ids": ids})
	})
	return out, err
}

func presetData(p api.Preset) map[string]any {
	return map[string]any{"name": p.Name, "kind": p.Kind, "value": p.Value, "scope": p.Scope, "enabled": p.Enabled}
}

// recordPreset tells the tablets (one change_log row per changed preset, late in the transaction as 0005 asks)
// and writes the audit entry.
func recordPreset(ctx context.Context, q *store.Queries, businessID uuid.UUID, by api.PresetActor, action string, changed []api.Preset, data map[string]any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	var target uuid.NullUUID
	if len(changed) == 1 {
		target = uuid.NullUUID{UUID: changed[0].ID, Valid: true}
	}
	if err := q.InsertPresetAuditLog(ctx, store.InsertPresetAuditLogParams{
		BusinessID: businessID, ActorMembershipID: by.MembershipID, ActorUserID: by.UserID, Action: action,
		TargetType: pgtype.Text{String: api.EntityDiscountPreset, Valid: true}, TargetID: target, Data: raw,
	}); err != nil {
		return fmt.Errorf("audit: %w", err)
	}
	for _, p := range changed {
		if err := q.InsertPresetChangeLog(ctx, store.InsertPresetChangeLogParams{
			BusinessID: businessID, Entity: api.EntityDiscountPreset, EntityID: p.ID, Op: "upsert",
		}); err != nil {
			return fmt.Errorf("change log: %w", err)
		}
	}
	return nil
}

func checkPresetName(name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" || utf8.RuneCountInString(name) > api.MaxPresetNameLength {
		return "", apperr.ErrValidation.WithDetail("Nama diskon tidak valid.").
			WithField("name", "invalid", fmt.Sprintf("Nama wajib, paling panjang %d karakter.", api.MaxPresetNameLength))
	}
	return name, nil
}

// checkPresetValue validates what a preset may hold, as a plain discount (CORE-12): percent in basis points
// 1..10000, amount in whole rupiah >= 1.
func checkPresetValue(kind string, value int64, scope string) error {
	switch scope {
	case api.PresetScopeOrder, api.PresetScopeLine, api.PresetScopeBoth:
	default:
		return apperr.ErrValidation.WithDetail("Cakupan diskon tidak valid.").WithField("scope", "invalid", "Pilih pesanan, item, atau keduanya.")
	}
	switch kind {
	case api.PresetKindPercent:
		if value < 1 || value > api.MaxPresetPercentBP {
			return apperr.ErrValidation.WithDetail("Nilai diskon tidak valid.").WithField("value", "invalid", "Persen harus lebih dari 0 dan paling banyak 100.")
		}
	case api.PresetKindAmount:
		if value < 1 || value > api.MaxPresetAmount {
			return apperr.ErrValidation.WithDetail("Nilai diskon tidak valid.").WithField("value", "invalid", "Potongan rupiah harus paling sedikit 1.")
		}
	default:
		return apperr.ErrValidation.WithDetail("Jenis diskon tidak valid.").WithField("kind", "invalid", "Pilih persen atau rupiah.")
	}
	return nil
}

func isUniqueViolation(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

// DevicePreset is the "discount_preset" entity as a tablet receives it: what the discount dialog lists, in Sort
// order. Value is basis points for percent and rupiah for amount, the units of a typed discount.
type DevicePreset struct {
	ID    uuid.UUID `json:"id"`
	Name  string    `json:"name"`
	Kind  string    `json:"kind"`
	Value int64     `json:"value"`
	Scope string    `json:"scope"`
	Sort  int32     `json:"sort"`
}

// PresetReader serves the "discount_preset" entity to sync: the enabled, unarchived presets of the business.
// A disabled or archived one is missing from the result, which sync sends as archive.
func PresetReader() syncapi.Reader { return presetReader{} }

type presetReader struct{}

func (presetReader) enabled(ctx context.Context, tx pgx.Tx, d syncapi.Device) ([]syncapi.Item, error) {
	rows, err := store.New(tx).EnabledDiscountPresets(ctx, d.BusinessID)
	if err != nil {
		return nil, err
	}
	items := make([]syncapi.Item, 0, len(rows))
	for _, r := range rows {
		raw, err := json.Marshal(DevicePreset{ID: r.ID, Name: r.Name, Kind: r.Kind, Value: r.Value, Scope: r.Scope, Sort: r.Sort})
		if err != nil {
			return nil, err
		}
		items = append(items, syncapi.Item{ID: r.ID, Data: raw})
	}
	return items, nil
}

func (r presetReader) Read(ctx context.Context, tx pgx.Tx, d syncapi.Device, ids []uuid.UUID) (map[uuid.UUID]json.RawMessage, error) {
	items, err := r.enabled(ctx, tx, d)
	if err != nil {
		return nil, err
	}
	want := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		want[id] = true
	}
	out := map[uuid.UUID]json.RawMessage{}
	for _, it := range items {
		if want[it.ID] {
			out[it.ID] = it.Data
		}
	}
	return out, nil
}

func (r presetReader) Snapshot(ctx context.Context, tx pgx.Tx, d syncapi.Device, after uuid.UUID, limit int) ([]syncapi.Item, error) {
	items, err := r.enabled(ctx, tx, d)
	if err != nil {
		return nil, err
	}
	var out []syncapi.Item
	for _, it := range items {
		if it.ID.String() > after.String() {
			out = append(out, it)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID.String() < out[j].ID.String() })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

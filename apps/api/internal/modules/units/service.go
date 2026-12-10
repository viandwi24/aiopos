package units

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	platform "pos/api/internal/core/platform/api"
	"pos/api/internal/modules/units/api"
	"pos/api/internal/modules/units/store"
	"pos/api/internal/platform/tenant"
)

// Service is the admin side of the module (api.Service).
type Service struct {
	run     *tenant.Runner
	modules platform.Modules
}

var _ api.Service = (*Service)(nil)

// NewService returns the admin service. modules answers whether the module is on for a business.
func NewService(run *tenant.Runner, modules platform.Modules) *Service {
	return &Service{run: run, modules: modules}
}

// Limits of one variant's setup.
const (
	maxUnits     = 20
	maxTiers     = 20
	maxMoney     = 2_000_000_000
	maxNameRunes = 20
)

// tx opens a transaction and refuses it when the module is off. write=false uses a read transaction.
func (s *Service) tx(ctx context.Context, businessID uuid.UUID, write bool, fn func(ctx context.Context, tx pgx.Tx, q *store.Queries) error) error {
	ctx = tenant.WithBusiness(ctx, businessID)
	body := func(ctx context.Context, tx pgx.Tx) error {
		on, err := s.modules.ActiveKeys(ctx, tx)
		if err != nil {
			return err
		}
		if !on[api.Key] {
			return api.ErrNotActive.WithDetail("Nyalakan modul Satuan dan grosir lebih dulu.")
		}
		return fn(ctx, tx, store.New(tx))
	}
	if write {
		return s.run.Tx(ctx, businessID, body)
	}
	return s.run.ReadTx(ctx, businessID, body)
}

func invalid(field, format string, args ...any) error {
	msg := fmt.Sprintf(format, args...)
	return api.ErrInvalid.WithDetail("%s", msg).WithField(field, "invalid", msg)
}

func pgCode(err error) (code, constraint string) {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		return pg.Code, pg.ConstraintName
	}
	return "", ""
}

func textPtr(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	return &t.String
}

func pgText(s *string) pgtype.Text {
	if s == nil || strings.TrimSpace(*s) == "" {
		return pgtype.Text{}
	}
	return pgtype.Text{String: strings.TrimSpace(*s), Valid: true}
}

// List implements api.Service.
func (s *Service) List(ctx context.Context, businessID uuid.UUID) ([]api.VariantSummary, error) {
	var out []api.VariantSummary
	err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		rows, err := q.ListUnitVariants(ctx, businessID)
		if err != nil {
			return fmt.Errorf("list unit variants: %w", err)
		}
		out = make([]api.VariantSummary, 0, len(rows))
		for _, r := range rows {
			out = append(out, api.VariantSummary{
				VariantID: r.VariantID, ProductID: r.ProductID, ProductName: r.ProductName, VariantName: r.VariantName,
				SKU: r.Sku, BasePrice: r.Price, BaseUnit: r.BaseUnit, UnitsCount: r.UnitsCount, TiersCount: r.TiersCount,
			})
		}
		return nil
	})
	return out, err
}

// Get implements api.Service.
func (s *Service) Get(ctx context.Context, businessID, variantID uuid.UUID) (api.VariantUnits, error) {
	var out api.VariantUnits
	err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		var err error
		out, err = read(ctx, q, businessID, variantID)
		return err
	})
	return out, err
}

// read assembles the setup of one variant; a plain variant comes back with Configured false.
func read(ctx context.Context, q *store.Queries, businessID, variantID uuid.UUID) (api.VariantUnits, error) {
	v, err := q.VariantForUnits(ctx, store.VariantForUnitsParams{BusinessID: businessID, ID: variantID})
	if errors.Is(err, pgx.ErrNoRows) {
		return api.VariantUnits{}, api.ErrNotFound.WithDetail("Varian %s tidak ada di katalog.", variantID)
	}
	if err != nil {
		return api.VariantUnits{}, fmt.Errorf("variant: %w", err)
	}
	out := api.VariantUnits{
		VariantID: v.ID, ProductID: v.ProductID, ProductName: v.ProductName, VariantName: v.VariantName, SKU: v.Sku,
		BasePrice: v.Price, BaseTiers: []api.Tier{}, Units: []api.Unit{},
	}
	cfg, err := q.GetUnitVariant(ctx, store.GetUnitVariantParams{BusinessID: businessID, VariantID: variantID})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && cfg.ArchivedAt != nil) {
		return out, nil
	}
	if err != nil {
		return api.VariantUnits{}, fmt.Errorf("unit variant: %w", err)
	}
	conf, err := loadConfigs(ctx, q, businessID, []uuid.UUID{variantID})
	if err != nil {
		return api.VariantUnits{}, err
	}
	c := conf[variantID]
	out.Configured, out.BaseUnit, out.BaseTiers, out.Units = true, cfg.BaseUnit, c.BaseTiers, c.Units
	return out, nil
}

// config is the unit setup of one variant without the catalog's own fields.
type config struct {
	BaseTiers []api.Tier
	Units     []api.Unit
}

// loadConfigs reads the live units and the tiers of variants, grouped.
func loadConfigs(ctx context.Context, q *store.Queries, businessID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]*config, error) {
	out := make(map[uuid.UUID]*config, len(ids))
	for _, id := range ids {
		out[id] = &config{BaseTiers: []api.Tier{}, Units: []api.Unit{}}
	}
	units, err := q.UnitsOfVariants(ctx, store.UnitsOfVariantsParams{BusinessID: businessID, Ids: ids})
	if err != nil {
		return nil, fmt.Errorf("units: %w", err)
	}
	for _, u := range units {
		c := out[u.VariantID]
		if c == nil {
			continue
		}
		c.Units = append(c.Units, api.Unit{ID: u.ID, Name: u.Name, FactorMilli: u.FactorMilli, Price: u.Price, Barcode: textPtr(u.Barcode), Tiers: []api.Tier{}, OutletPrices: []api.OutletPrice{}})
	}
	// Pointers are taken once every unit is in: appending later would move the slice and leave earlier ones stale.
	byUnit := map[uuid.UUID]*api.Unit{}
	for _, c := range out {
		for i := range c.Units {
			byUnit[c.Units[i].ID] = &c.Units[i]
		}
	}
	if len(units) > 0 {
		unitIDs := make([]uuid.UUID, 0, len(units))
		for _, u := range units {
			unitIDs = append(unitIDs, u.ID)
		}
		prices, err := q.OutletPricesOfUnits(ctx, store.OutletPricesOfUnitsParams{BusinessID: businessID, UnitIds: unitIDs})
		if err != nil {
			return nil, fmt.Errorf("unit outlet prices: %w", err)
		}
		for _, p := range prices {
			if u := byUnit[p.UnitID]; u != nil {
				u.OutletPrices = append(u.OutletPrices, api.OutletPrice{OutletID: p.OutletID, Price: p.Price})
			}
		}
	}
	tiers, err := q.TiersOfVariants(ctx, store.TiersOfVariantsParams{BusinessID: businessID, Ids: ids})
	if err != nil {
		return nil, fmt.Errorf("tiers: %w", err)
	}
	for _, t := range tiers {
		c := out[t.VariantID]
		if c == nil {
			continue
		}
		tier := api.Tier{MinQtyMilli: t.MinQtyMilli, Price: t.Price}
		if !t.UnitID.Valid {
			c.BaseTiers = append(c.BaseTiers, tier)
		} else if u := byUnit[t.UnitID.UUID]; u != nil {
			u.Tiers = append(u.Tiers, tier)
		}
	}
	return out, nil
}

func checkTiers(field string, tiers []api.Tier) error {
	if len(tiers) > maxTiers {
		return invalid(field, "Paling banyak %d tingkat harga.", maxTiers)
	}
	seen := map[int64]bool{}
	for _, t := range tiers {
		switch {
		case t.MinQtyMilli < 1 || t.MinQtyMilli > MaxTierQtyMilli:
			return invalid(field, "Jumlah awal tingkat harga harus antara 0,001 dan 9.999,999.")
		case t.Price < 0 || t.Price > maxMoney:
			return invalid(field, "Harga tingkat harus Rp0 sampai Rp2.000.000.000.")
		case seen[t.MinQtyMilli]:
			return invalid(field, "Dua tingkat harga tidak boleh mulai di jumlah yang sama.")
		}
		seen[t.MinQtyMilli] = true
	}
	return nil
}

func validate(in api.Input) (api.Input, error) {
	in.BaseUnit = strings.TrimSpace(in.BaseUnit)
	if n := len([]rune(in.BaseUnit)); n < 1 || n > maxNameRunes {
		return in, invalid("base_unit", "Nama satuan dasar harus 1 sampai %d huruf.", maxNameRunes)
	}
	if len(in.Units) > maxUnits {
		return in, invalid("units", "Paling banyak %d satuan tambahan.", maxUnits)
	}
	if err := checkTiers("base_tiers", in.BaseTiers); err != nil {
		return in, err
	}
	names := map[string]bool{strings.ToLower(in.BaseUnit): true}
	ids := map[uuid.UUID]bool{}
	for i := range in.Units {
		u := &in.Units[i]
		u.Name = strings.TrimSpace(u.Name)
		key := strings.ToLower(u.Name)
		switch {
		case u.ID == uuid.Nil:
			return in, invalid("units", "Setiap satuan butuh id.")
		case ids[u.ID]:
			return in, invalid("units", "Id satuan kembar.")
		case len([]rune(u.Name)) < 1 || len([]rune(u.Name)) > maxNameRunes:
			return in, invalid("units", "Nama satuan harus 1 sampai %d huruf.", maxNameRunes)
		case names[key]:
			return in, invalid("units", "Nama satuan %q kembar (termasuk satuan dasar).", u.Name)
		case u.FactorMilli < MinFactorMilli || u.FactorMilli > MaxFactorMilli:
			return in, invalid("units", "Isi satuan %q harus antara 0,001 dan 100.000 satuan dasar.", u.Name)
		case u.Price < 0 || u.Price > maxMoney:
			return in, invalid("units", "Harga satuan %q harus Rp0 sampai Rp2.000.000.000.", u.Name)
		}
		if u.Barcode != nil {
			b := strings.TrimSpace(*u.Barcode)
			if b == "" {
				u.Barcode = nil
			} else if len(b) > 64 {
				return in, invalid("units", "Barcode paling panjang 64 karakter.")
			} else {
				u.Barcode = &b
			}
		}
		if err := checkTiers("units", u.Tiers); err != nil {
			return in, err
		}
		seenOutlet := map[uuid.UUID]bool{}
		for _, op := range u.OutletPrices {
			switch {
			case op.OutletID == uuid.Nil:
				return in, invalid("units", "Harga outlet butuh outlet.")
			case op.Price < 0 || op.Price > maxMoney:
				return in, invalid("units", "Harga outlet harus Rp0 sampai Rp2.000.000.000.")
			case seenOutlet[op.OutletID]:
				return in, invalid("units", "Satuan %q punya dua harga untuk outlet yang sama.", u.Name)
			}
			seenOutlet[op.OutletID] = true
		}
		ids[u.ID] = true
		names[key] = true
	}
	return in, nil
}

// Put implements api.Service: the whole setup of a variant replaced in one transaction.
func (s *Service) Put(ctx context.Context, businessID, variantID uuid.UUID, in api.Input, by api.Actor) (api.VariantUnits, error) {
	in, err := validate(in)
	if err != nil {
		return api.VariantUnits{}, err
	}
	var out api.VariantUnits
	err = s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		var err error
		out, err = putSetup(ctx, q, businessID, variantID, in, by)
		return err
	})
	return out, err
}

// putSetup writes a validated setup inside an open transaction (Put, and the product import through ImportHook).
func putSetup(ctx context.Context, q *store.Queries, businessID, variantID uuid.UUID, in api.Input, by api.Actor) (api.VariantUnits, error) {
	if _, err := q.VariantForUnits(ctx, store.VariantForUnitsParams{BusinessID: businessID, ID: variantID}); errors.Is(err, pgx.ErrNoRows) {
		return api.VariantUnits{}, api.ErrNotFound.WithDetail("Varian %s tidak ada di katalog.", variantID)
	} else if err != nil {
		return api.VariantUnits{}, fmt.Errorf("variant: %w", err)
	}
	if err := q.UpsertUnitVariant(ctx, store.UpsertUnitVariantParams{BusinessID: businessID, VariantID: variantID, BaseUnit: in.BaseUnit}); err != nil {
		return api.VariantUnits{}, fmt.Errorf("upsert unit variant: %w", err)
	}
	keep := make([]uuid.UUID, 0, len(in.Units))
	for i, u := range in.Units {
		if u.Barcode != nil {
			taken, err := q.BarcodeTaken(ctx, store.BarcodeTakenParams{BusinessID: businessID, Barcode: pgtype.Text{String: *u.Barcode, Valid: true}, VariantID: variantID})
			if err != nil {
				return api.VariantUnits{}, fmt.Errorf("barcode: %w", err)
			}
			if taken {
				return api.VariantUnits{}, api.ErrBarcodeTaken.WithDetail("Barcode %s sudah dipakai barang lain.", *u.Barcode).WithField("units", "taken", "Barcode sudah dipakai.")
			}
		}
		n, err := q.UpsertUnit(ctx, store.UpsertUnitParams{
			ID: u.ID, BusinessID: businessID, VariantID: variantID, Name: u.Name, FactorMilli: u.FactorMilli, Price: u.Price,
			Barcode: pgText(u.Barcode), Sort: int32(i),
		})
		if code, c := pgCode(err); code == "23505" && c == "units_variant_units_barcode" {
			return api.VariantUnits{}, api.ErrBarcodeTaken.WithDetail("Barcode satuan %q sudah dipakai.", u.Name)
		} else if code == "42501" {
			return api.VariantUnits{}, invalid("units", "Id satuan %s sudah dipakai di tempat lain.", u.ID)
		} else if code == "23505" {
			return api.VariantUnits{}, invalid("units", "Nama satuan %q sudah dipakai di barang ini.", u.Name)
		}
		if err != nil {
			return api.VariantUnits{}, fmt.Errorf("upsert unit: %w", err)
		}
		if n == 0 {
			return api.VariantUnits{}, invalid("units", "Id satuan %s sudah dipakai di tempat lain.", u.ID)
		}
		keep = append(keep, u.ID)
	}
	if err := q.ArchiveUnitsExcept(ctx, store.ArchiveUnitsExceptParams{BusinessID: businessID, VariantID: variantID, Keep: keep}); err != nil {
		return api.VariantUnits{}, fmt.Errorf("archive units: %w", err)
	}
	if err := putOutletPrices(ctx, q, businessID, in.Units, by); err != nil {
		return api.VariantUnits{}, err
	}
	if err := q.DeleteTiersOfVariant(ctx, store.DeleteTiersOfVariantParams{BusinessID: businessID, VariantID: variantID}); err != nil {
		return api.VariantUnits{}, fmt.Errorf("clear tiers: %w", err)
	}
	insert := func(unit uuid.NullUUID, tiers []api.Tier) error {
		for _, t := range tiers {
			id, err := uuid.NewV7()
			if err != nil {
				return err
			}
			if err := q.InsertTier(ctx, store.InsertTierParams{
				ID: id, BusinessID: businessID, VariantID: variantID, UnitID: unit, MinQtyMilli: t.MinQtyMilli, Price: t.Price,
			}); err != nil {
				return fmt.Errorf("insert tier: %w", err)
			}
		}
		return nil
	}
	if err := insert(uuid.NullUUID{}, in.BaseTiers); err != nil {
		return api.VariantUnits{}, err
	}
	for _, u := range in.Units {
		if err := insert(uuid.NullUUID{UUID: u.ID, Valid: true}, u.Tiers); err != nil {
			return api.VariantUnits{}, err
		}
	}
	if err := changed(ctx, q, businessID, variantID, "upsert"); err != nil {
		return api.VariantUnits{}, err
	}
	if err := audit(ctx, q, businessID, by, "units.variant_saved", variantID, map[string]any{
		"base_unit": in.BaseUnit, "units": len(in.Units), "base_tiers": len(in.BaseTiers),
	}); err != nil {
		return api.VariantUnits{}, err
	}
	return read(ctx, q, businessID, variantID)
}

// putOutletPrices replaces the outlet prices of the units whose list is set (non-nil); the others keep theirs. An
// outlet must exist, be active and belong to the business.
func putOutletPrices(ctx context.Context, q *store.Queries, businessID uuid.UUID, units []api.Unit, by api.Actor) error {
	var active map[uuid.UUID]bool
	for _, u := range units {
		if u.OutletPrices == nil {
			continue
		}
		if active == nil {
			ids, err := q.ActiveOutletIDs(ctx, businessID)
			if err != nil {
				return fmt.Errorf("outlets: %w", err)
			}
			active = make(map[uuid.UUID]bool, len(ids))
			for _, id := range ids {
				active[id] = true
			}
		}
		if err := q.DeleteOutletPricesOfUnit(ctx, store.DeleteOutletPricesOfUnitParams{BusinessID: businessID, UnitID: u.ID}); err != nil {
			return fmt.Errorf("clear unit outlet prices: %w", err)
		}
		for _, op := range u.OutletPrices {
			if !active[op.OutletID] {
				return invalid("units", "Outlet %s tidak ditemukan atau sudah diarsipkan.", op.OutletID)
			}
			if err := q.UpsertUnitOutletPrice(ctx, store.UpsertUnitOutletPriceParams{
				BusinessID: businessID, OutletID: op.OutletID, UnitID: u.ID, Price: op.Price, UpdatedBy: by.MembershipID,
			}); err != nil {
				return fmt.Errorf("unit outlet price: %w", err)
			}
		}
	}
	return nil
}

// Remove implements api.Service: the variant goes back to its base unit only.
func (s *Service) Remove(ctx context.Context, businessID, variantID uuid.UUID, by api.Actor) error {
	return s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		cfg, err := q.GetUnitVariant(ctx, store.GetUnitVariantParams{BusinessID: businessID, VariantID: variantID})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && cfg.ArchivedAt != nil) {
			return api.ErrNotFound.WithDetail("Varian %s belum punya pengaturan satuan.", variantID)
		}
		if err != nil {
			return fmt.Errorf("unit variant: %w", err)
		}
		if err := q.ArchiveUnitsExcept(ctx, store.ArchiveUnitsExceptParams{BusinessID: businessID, VariantID: variantID, Keep: []uuid.UUID{}}); err != nil {
			return fmt.Errorf("archive units: %w", err)
		}
		if err := q.DeleteTiersOfVariant(ctx, store.DeleteTiersOfVariantParams{BusinessID: businessID, VariantID: variantID}); err != nil {
			return fmt.Errorf("clear tiers: %w", err)
		}
		if _, err := q.ArchiveUnitVariant(ctx, store.ArchiveUnitVariantParams{BusinessID: businessID, VariantID: variantID}); err != nil {
			return fmt.Errorf("archive unit variant: %w", err)
		}
		if err := changed(ctx, q, businessID, variantID, "archive"); err != nil {
			return err
		}
		return audit(ctx, q, businessID, by, "units.variant_removed", variantID, map[string]any{})
	})
}

func changed(ctx context.Context, q *store.Queries, businessID, variantID uuid.UUID, op string) error {
	return q.InsertChangeLog(ctx, store.InsertChangeLogParams{BusinessID: businessID, Entity: api.EntityVariantUnits, EntityID: variantID, Op: op})
}

func audit(ctx context.Context, q *store.Queries, businessID uuid.UUID, by api.Actor, action string, target uuid.UUID, data any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return q.InsertAuditLog(ctx, store.InsertAuditLogParams{
		BusinessID: businessID, ActorMembershipID: by.MembershipID, ActorUserID: by.UserID, Action: action,
		TargetType: pgtype.Text{String: "units", Valid: true}, TargetID: uuid.NullUUID{UUID: target, Valid: true}, Data: raw,
	})
}

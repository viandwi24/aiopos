package units

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	catalogapi "pos/api/internal/core/catalog/api"
	platform "pos/api/internal/core/platform/api"
	"pos/api/internal/modules/units/api"
	"pos/api/internal/modules/units/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/tenant"
)

// ImportHook lets the product import and export carry unit columns (docs/specs/modules/retail-units.md, "Impor dan
// ekspor produk"). A file only sets or adds units: a unit of the file is matched to the variant's unit of the same
// name (case ignored) and gets the file's factor and price, keeping its barcode, tiers and outlet prices; a name the
// variant does not have is added. Nothing is ever removed or cleared by a file, and a blank cell changes nothing.
type ImportHook struct {
	modules platform.Modules
}

var _ catalogapi.UnitsHook = (*ImportHook)(nil)

// NewImportHook returns the hook; modules answers whether the module is on for a business.
func NewImportHook(modules platform.Modules) *ImportHook { return &ImportHook{modules: modules} }

// Active implements catalogapi.UnitsHook.
func (h *ImportHook) Active(ctx context.Context, tx pgx.Tx, businessID uuid.UUID) (bool, error) {
	on, err := h.modules.ActiveKeys(tenant.WithBusiness(ctx, businessID), tx)
	if err != nil {
		return false, err
	}
	return on[api.Key], nil
}

func message(err error) string {
	if e, ok := apperr.As(err); ok && e.Detail() != "" {
		return e.Detail()
	}
	return err.Error()
}

// Check implements catalogapi.UnitsHook: a new variant has no earlier setup, so the base unit is required.
func (h *ImportHook) Check(in catalogapi.ImportUnits) string {
	if strings.TrimSpace(in.BaseUnit) == "" {
		return "Isi satuan dasar bila barang ini diberi satuan lain."
	}
	_, err := validate(merge(nil, in))
	if err != nil {
		return message(err)
	}
	return ""
}

// merge builds the setup a row asks for on top of the current one (nil: a variant without a setup).
func merge(cur *api.VariantUnits, in catalogapi.ImportUnits) api.Input {
	out := api.Input{BaseUnit: strings.TrimSpace(in.BaseUnit), BaseTiers: []api.Tier{}}
	if cur != nil && cur.Configured {
		out.BaseTiers = cur.BaseTiers
		out.Units = append(out.Units, cur.Units...)
		for i := range out.Units {
			out.Units[i].OutletPrices = nil // a file never touches outlet prices
		}
		if out.BaseUnit == "" {
			out.BaseUnit = cur.BaseUnit
		}
	}
	for _, w := range in.Units {
		name := strings.TrimSpace(w.Name)
		found := false
		for i := range out.Units {
			if strings.EqualFold(out.Units[i].Name, name) {
				out.Units[i].FactorMilli, out.Units[i].Price = w.FactorMilli, w.Price
				found = true
				break
			}
		}
		if !found {
			id, err := uuid.NewV7()
			if err != nil {
				id = uuid.New()
			}
			out.Units = append(out.Units, api.Unit{ID: id, Name: name, FactorMilli: w.FactorMilli, Price: w.Price, Tiers: []api.Tier{}})
		}
	}
	return out
}

func sameSetup(cur api.VariantUnits, want api.Input) bool {
	if !cur.Configured || cur.BaseUnit != want.BaseUnit || len(cur.Units) != len(want.Units) {
		return false
	}
	for i, u := range cur.Units {
		w := want.Units[i]
		if u.ID != w.ID || u.FactorMilli != w.FactorMilli || u.Price != w.Price {
			return false
		}
	}
	return true
}

// Plan implements catalogapi.UnitsHook.
func (h *ImportHook) Plan(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, wanted map[uuid.UUID]catalogapi.ImportUnits) (map[uuid.UUID]catalogapi.UnitsPlan, error) {
	q := store.New(tx)
	out := make(map[uuid.UUID]catalogapi.UnitsPlan, len(wanted))
	for id, w := range wanted {
		cur, err := read(ctx, q, businessID, id)
		if err != nil {
			return nil, err
		}
		in := merge(&cur, w)
		if strings.TrimSpace(in.BaseUnit) == "" {
			out[id] = catalogapi.UnitsPlan{Problem: "Isi satuan dasar bila barang ini diberi satuan lain."}
			continue
		}
		in, err = validate(in)
		if err != nil {
			out[id] = catalogapi.UnitsPlan{Problem: message(err)}
			continue
		}
		out[id] = catalogapi.UnitsPlan{Changed: !sameSetup(cur, in)}
	}
	return out, nil
}

// Apply implements catalogapi.UnitsHook.
func (h *ImportHook) Apply(ctx context.Context, tx pgx.Tx, businessID, variantID uuid.UUID, in catalogapi.ImportUnits) error {
	q := store.New(tx)
	cur, err := read(ctx, q, businessID, variantID)
	if err != nil {
		return err
	}
	want, err := validate(merge(&cur, in))
	if err != nil {
		return err
	}
	if sameSetup(cur, want) {
		return nil
	}
	var by api.Actor
	if p, ok := auth.PrincipalFrom(ctx); ok {
		by = api.Actor{
			MembershipID: uuid.NullUUID{UUID: p.MembershipID, Valid: p.MembershipID != uuid.Nil},
			UserID:       uuid.NullUUID{UUID: p.UserID, Valid: p.UserID != uuid.Nil},
		}
	}
	if _, err := putSetup(ctx, q, businessID, variantID, want, by); err != nil {
		return fmt.Errorf("units import: %w", err)
	}
	return nil
}

// Export implements catalogapi.UnitsHook.
func (h *ImportHook) Export(ctx context.Context, tx pgx.Tx, businessID uuid.UUID) (map[uuid.UUID]catalogapi.ImportUnits, error) {
	q := store.New(tx)
	vs, err := q.ExportUnitVariants(ctx, businessID)
	if err != nil {
		return nil, fmt.Errorf("export unit variants: %w", err)
	}
	out := make(map[uuid.UUID]catalogapi.ImportUnits, len(vs))
	for _, v := range vs {
		out[v.VariantID] = catalogapi.ImportUnits{BaseUnit: v.BaseUnit}
	}
	us, err := q.ExportUnits(ctx, businessID)
	if err != nil {
		return nil, fmt.Errorf("export units: %w", err)
	}
	for _, u := range us {
		e, ok := out[u.VariantID]
		if !ok || len(e.Units) >= catalogapi.MaxImportUnits {
			continue
		}
		e.Units = append(e.Units, catalogapi.ImportUnit{Name: u.Name, FactorMilli: u.FactorMilli, Price: u.Price})
		out[u.VariantID] = e
	}
	return out, nil
}

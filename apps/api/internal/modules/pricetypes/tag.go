package pricetypes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	platform "pos/api/internal/core/platform/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/modules/pricetypes/api"
	"pos/api/internal/modules/pricetypes/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/tenant"
)

func reject(code, title, format string, args ...any) *apperr.Error {
	return apperr.New(apperr.KindUnprocessable, code, title).WithDetail(format, args...)
}

// Mismatch is one line of a sale whose unit price is not the price of the type the sale was priced with.
type Mismatch struct {
	LineID    uuid.UUID `json:"line_id"`
	VariantID uuid.UUID `json:"variant_id"`
	Expected  int64     `json:"expected"`
	Actual    int64     `json:"actual"`
}

// OrderLine is what CheckLines needs of a sale line.
type OrderLine struct {
	ID        uuid.UUID
	VariantID uuid.UUID
	UnitPrice int64
	Active    bool
	// BaseUnit is false for a line sold in another unit (retail.units): a type price is for the base unit only (v1).
	BaseUnit bool
}

// CheckLines is the server's price check of a sale: every active base-unit line whose variant has a price for
// the type must carry exactly that price. A line without a price for the type is not checked (it is sold at
// the ordinary price, or at another module's price). Pure, so the cashier's rule and the server's can be tested
// against one table.
func CheckLines(lines []OrderLine, typePrice map[uuid.UUID]int64) []Mismatch {
	out := []Mismatch{}
	for _, l := range lines {
		if !l.Active || !l.BaseUnit {
			continue
		}
		if want, ok := typePrice[l.VariantID]; ok && want != l.UnitPrice {
			out = append(out, Mismatch{LineID: l.ID, VariantID: l.VariantID, Expected: want, Actual: l.UnitPrice})
		}
	}
	return out
}

// baseUnit reads order_lines.ext (kept for a line that carries the factor there; units_order_lines is the source the server uses): a line sold in a unit other than the base one has retail.units.unit_factor != 1.
func baseUnit(ext []byte) bool {
	if len(ext) == 0 {
		return true
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(ext, &m) != nil {
		return true
	}
	raw, ok := m["retail.units"]
	if !ok {
		return true
	}
	var u struct {
		Factor json.Number `json:"unit_factor"`
	}
	if json.Unmarshal(raw, &u) != nil || u.Factor == "" {
		return true
	}
	return u.Factor.String() == "1" || u.Factor.String() == "1.0" || u.Factor.String() == "1.000"
}

// Tag is the handler of the mutation retail.price_types.tag: the cashier says which type a sale was priced with.
// It is pushed right after the order.complete of that sale, so the sale is on the server. The server compares the
// sale's lines with the type's prices and stores what it found (one append-only row per order). A difference, or a
// type on a sale without a customer, answers needs_review (price_unverified); the sale itself is never touched.
func Tag(modules platform.Modules) syncapi.Handler {
	return syncapi.HandlerFunc(func(ctx context.Context, tx pgx.Tx, d syncapi.Device, m syncapi.Mutation) (syncapi.Verdict, error) {
		var p struct {
			OrderID uuid.UUID `json:"order_id"`
			TypeID  uuid.UUID `json:"type_id"`
		}
		if err := json.Unmarshal(m.Payload, &p); err != nil || p.OrderID == uuid.Nil || p.TypeID == uuid.Nil {
			return syncapi.Verdict{}, reject(api.RejectInvalidPayload, "Isi penandaan tipe tidak valid", "Butuh order_id dan type_id.")
		}
		on, err := modules.ActiveKeys(tenant.WithBusiness(ctx, d.BusinessID), tx)
		if err != nil {
			return syncapi.Verdict{}, err
		}
		if !on[api.Key] {
			return syncapi.Verdict{}, reject(api.RejectModuleInactive, "Modul tipe harga tidak aktif", "Modul Tipe pelanggan dan harga mati; penjualan tidak ditandai.")
		}
		q := store.New(tx)
		customer, err := q.OrderForTag(ctx, store.OrderForTagParams{BusinessID: d.BusinessID, ID: p.OrderID})
		if errors.Is(err, pgx.ErrNoRows) {
			return syncapi.Verdict{}, reject(api.RejectUnknownOrder, "Pesanan tidak ada di server", "Pesanan %s belum atau tidak tersimpan di server; tipe tidak ditandai.", p.OrderID)
		}
		if err != nil {
			return syncapi.Verdict{}, err
		}
		if prior, err := q.GetOrderTag(ctx, store.GetOrderTagParams{BusinessID: d.BusinessID, OrderID: p.OrderID}); err == nil {
			return verdictOf(prior.Status), nil // a resend (or a second device): the first tag stands
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return syncapi.Verdict{}, err
		}
		t, err := q.GetType(ctx, store.GetTypeParams{BusinessID: d.BusinessID, ID: p.TypeID})
		if errors.Is(err, pgx.ErrNoRows) {
			return syncapi.Verdict{}, reject(api.RejectUnknownType, "Tipe tidak dikenal", "Tipe %s tidak ada di usaha ini.", p.TypeID)
		}
		if err != nil {
			return syncapi.Verdict{}, err
		}
		rows, err := q.OrderLinesForTag(ctx, store.OrderLinesForTagParams{BusinessID: d.BusinessID, OrderID: p.OrderID})
		if err != nil {
			return syncapi.Verdict{}, fmt.Errorf("lines: %w", err)
		}
		lines := make([]OrderLine, 0, len(rows))
		variantIDs := make([]uuid.UUID, 0, len(rows))
		for _, r := range rows {
			lines = append(lines, OrderLine{ID: r.ID, VariantID: r.VariantID, UnitPrice: r.UnitPrice, Active: r.Status == "active", BaseUnit: r.BaseUnit && baseUnit(r.Ext)})
			variantIDs = append(variantIDs, r.VariantID)
		}
		prices, err := q.TypePricesFor(ctx, store.TypePricesForParams{BusinessID: d.BusinessID, TypeID: p.TypeID, VariantIds: variantIDs})
		if err != nil {
			return syncapi.Verdict{}, fmt.Errorf("type prices: %w", err)
		}
		byVariant := make(map[uuid.UUID]int64, len(prices))
		for _, pr := range prices {
			byVariant[pr.VariantID] = pr.Price
		}
		mismatches := CheckLines(lines, byVariant)
		status := api.StatusOK
		switch {
		case len(mismatches) > 0:
			status = api.StatusUnverified
		case !customer.Valid:
			status = api.StatusNoCustomer
		}
		raw, err := json.Marshal(mismatches)
		if err != nil {
			return syncapi.Verdict{}, err
		}
		id, err := uuid.NewV7()
		if err != nil {
			return syncapi.Verdict{}, err
		}
		if err := q.InsertOrderTag(ctx, store.InsertOrderTagParams{
			ID: id, BusinessID: d.BusinessID, OrderID: p.OrderID, TypeID: p.TypeID, TypeName: t.Name, Status: status, Mismatches: raw,
			CreatedBy: uuid.NullUUID{UUID: m.ActorID, Valid: m.ActorID != uuid.Nil},
		}); err != nil {
			return syncapi.Verdict{}, fmt.Errorf("insert tag: %w", err)
		}
		return verdictOf(status), nil
	})
}

func verdictOf(status string) syncapi.Verdict {
	if status == api.StatusOK {
		return syncapi.Verdict{}
	}
	return syncapi.Verdict{NeedsReview: true, Code: api.ReviewPriceUnverified}
}

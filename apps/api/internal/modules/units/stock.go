package units

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	platform "pos/api/internal/core/platform/api"
	stockapi "pos/api/internal/core/stock/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/modules/units/api"
	"pos/api/internal/modules/units/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/events"
	"pos/api/internal/platform/tenant"
)

type salesPayload struct {
	OrderID  uuid.UUID `json:"order_id"`
	RefundID uuid.UUID `json:"refund_id"`
}

func handler(rec stockapi.UnitStockRecorder) events.Handler {
	return func(ctx context.Context, tx pgx.Tx, ev events.Event) error {
		var p salesPayload
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return fmt.Errorf("units: payload of %s %s: %w", ev.Type, ev.ID, err)
		}
		switch ev.Type {
		case evOrderPaid:
			return takeSale(ctx, tx, rec, ev.BusinessID, p.OrderID, ev.ActorID, ev.DeviceID, ev.OccurredAt)
		case evRefundCreated:
			return giveBackRefund(ctx, tx, rec, ev, p.RefundID)
		}
		return nil
	}
}

// paid is true for an order that took stock (the core takes it on order.paid and keeps it through refunds).
func paid(status string) bool {
	return status == "paid" || status == "partially_refunded" || status == "refunded"
}

// takeSale writes the conversion movement of every unit line of a paid order. It is idempotent (each movement is
// keyed by its order line), and is called from both the order.paid subscription and the mutation that carries the
// units, whichever comes last: the units of a sale reach the server just after the sale, and the event can be
// delivered before them.
func takeSale(ctx context.Context, tx pgx.Tx, rec stockapi.UnitStockRecorder, businessID, orderID uuid.UUID, actor, device uuid.NullUUID, at time.Time) error {
	q := store.New(tx)
	o, err := q.OrderForUnits(ctx, store.OrderForUnitsParams{BusinessID: businessID, ID: orderID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("units: order %s: %w", orderID, err)
	}
	if !paid(o.Status) {
		return nil
	}
	lines, err := q.UnitLinesOfOrder(ctx, store.UnitLinesOfOrderParams{BusinessID: businessID, OrderID: orderID})
	if err != nil {
		return fmt.Errorf("units: lines of order %s: %w", orderID, err)
	}
	in := stockapi.UnitStock{RefID: orderID, OutletID: o.OutletID, ActorID: actor, DeviceID: device, At: at}
	for _, l := range lines {
		in.Lines = append(in.Lines, stockapi.UnitStockLine{
			LineID: l.OrderLineID, VariantID: l.VariantID, ExtraMilli: ExtraStockMilli(l.QtyMilli, l.FactorMilli),
		})
	}
	if len(in.Lines) == 0 {
		return nil
	}
	return rec.RecordUnitStock(ctx, tx, businessID, in)
}

// giveBackRefund returns the conversion for refunded lines when the cashier left "kembalikan ke stok" on (the same
// rule as the core): the refunded quantity (in the line's unit) times (factor - 1), to the outlet of the sale.
func giveBackRefund(ctx context.Context, tx pgx.Tx, rec stockapi.UnitStockRecorder, ev events.Event, refundID uuid.UUID) error {
	q := store.New(tx)
	r, err := q.RefundForUnits(ctx, store.RefundForUnitsParams{BusinessID: ev.BusinessID, ID: refundID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("units: refund %s: %w", refundID, err)
	}
	if !r.Restock {
		return nil
	}
	lines, err := q.RefundLinesWithUnits(ctx, store.RefundLinesWithUnitsParams{BusinessID: ev.BusinessID, RefundID: r.ID})
	if err != nil {
		return fmt.Errorf("units: lines of refund %s: %w", r.ID, err)
	}
	if len(lines) == 0 {
		return nil
	}
	in := stockapi.UnitStock{RefID: r.ID, OutletID: r.OutletID, Return: true, ActorID: ev.ActorID, DeviceID: ev.DeviceID, At: ev.OccurredAt}
	for _, l := range lines {
		in.Lines = append(in.Lines, stockapi.UnitStockLine{
			LineID: l.ID, VariantID: l.VariantID, ExtraMilli: ExtraStockMilli(l.QtyMilli, l.FactorMilli),
		})
	}
	return rec.RecordUnitStock(ctx, tx, ev.BusinessID, in)
}

func reject(code, title, format string, args ...any) *apperr.Error {
	return apperr.New(apperr.KindUnprocessable, code, title).WithDetail(format, args...)
}

type linesPayload struct {
	OrderID uuid.UUID `json:"order_id"`
	Lines   []struct {
		LineID          uuid.UUID  `json:"line_id"`
		UnitID          *uuid.UUID `json:"unit_id"`
		UnitName        string     `json:"unit_name"`
		UnitFactorMilli int64      `json:"unit_factor_milli"`
	} `json:"lines"`
}

// Lines is the handler of the mutation retail.units.lines: the cashier names the unit of each line of a sale that
// is already on the server (pushed right after order.complete). The server records each unit (append-only), checks
// the line's unit price against its own rules (a mismatch is flagged price_unverified, the sale stays) and takes the
// conversion from stock. Idempotent on the order line.
func Lines(modules platform.Modules, rec stockapi.UnitStockRecorder) syncapi.Handler {
	return syncapi.HandlerFunc(func(ctx context.Context, tx pgx.Tx, d syncapi.Device, m syncapi.Mutation) (syncapi.Verdict, error) {
		var p linesPayload
		if err := json.Unmarshal(m.Payload, &p); err != nil || p.OrderID == uuid.Nil || len(p.Lines) < 1 || len(p.Lines) > 500 {
			return syncapi.Verdict{}, reject(api.RejectInvalidPayload, "Isi satuan tidak valid", "Butuh order_id dan 1 sampai 500 baris.")
		}
		for _, l := range p.Lines {
			name := strings.TrimSpace(l.UnitName)
			if l.LineID == uuid.Nil || len([]rune(name)) < 1 || len([]rune(name)) > maxNameRunes ||
				l.UnitFactorMilli < MinFactorMilli || l.UnitFactorMilli > MaxFactorMilli {
				return syncapi.Verdict{}, reject(api.RejectInvalidPayload, "Isi satuan tidak valid", "Baris %s: nama atau isi satuan salah.", l.LineID)
			}
		}
		on, err := modules.ActiveKeys(tenant.WithBusiness(ctx, d.BusinessID), tx)
		if err != nil {
			return syncapi.Verdict{}, err
		}
		if !on[api.Key] {
			return syncapi.Verdict{}, reject(api.RejectModuleInactive, "Modul satuan tidak aktif", "Modul Satuan dan grosir mati; satuan tidak dicatat.")
		}
		q := store.New(tx)
		o, err := q.OrderForUnits(ctx, store.OrderForUnitsParams{BusinessID: d.BusinessID, ID: p.OrderID})
		if errors.Is(err, pgx.ErrNoRows) {
			return syncapi.Verdict{}, reject(api.RejectUnknownOrder, "Pesanan tidak ada di server",
				"Pesanan %s belum atau tidak tersimpan di server; satuan tidak dicatat.", p.OrderID)
		}
		if err != nil {
			return syncapi.Verdict{}, err
		}
		if o.OutletID != d.OutletID {
			return syncapi.Verdict{}, reject(api.RejectWrongScope, "Pesanan outlet lain", "Pesanan %s milik outlet lain.", p.OrderID)
		}
		verdict := syncapi.Verdict{}
		for _, l := range p.Lines {
			line, err := q.OrderLineForUnits(ctx, store.OrderLineForUnitsParams{BusinessID: d.BusinessID, ID: l.LineID})
			if errors.Is(err, pgx.ErrNoRows) || (err == nil && line.OrderID != p.OrderID) {
				return syncapi.Verdict{}, reject(api.RejectUnknownLine, "Baris bukan milik pesanan", "Baris %s bukan baris pesanan %s.", l.LineID, p.OrderID)
			}
			if err != nil {
				return syncapi.Verdict{}, err
			}
			factor := l.UnitFactorMilli
			name := strings.TrimSpace(l.UnitName)
			// A unit the server knows decides the factor: stock is taken with the server's content, never the device's. A
			// device that sent another content is flagged for the owner (the sale itself stays).
			if l.UnitID != nil {
				u, err := q.GetUnit(ctx, store.GetUnitParams{BusinessID: d.BusinessID, ID: *l.UnitID})
				if err != nil && !errors.Is(err, pgx.ErrNoRows) {
					return syncapi.Verdict{}, err
				}
				if err == nil && u.VariantID == line.VariantID && u.ArchivedAt == nil && u.FactorMilli >= MinFactorMilli && u.FactorMilli <= MaxFactorMilli {
					if u.FactorMilli != factor {
						factor = u.FactorMilli
						verdict = syncapi.Verdict{NeedsReview: true, Code: api.ReviewPriceUnverified}
					}
				}
			}
			expected, ok, err := expectedPrice(ctx, q, d.BusinessID, o.OutletID, line, l.UnitID, factor)
			if err != nil {
				return syncapi.Verdict{}, err
			}
			if !ok {
				verdict = syncapi.Verdict{NeedsReview: true, Code: api.ReviewPriceUnverified}
			}
			var unitID uuid.NullUUID
			if l.UnitID != nil {
				unitID = uuid.NullUUID{UUID: *l.UnitID, Valid: true}
			}
			rowID, err := uuid.NewV7()
			if err != nil {
				return syncapi.Verdict{}, err
			}
			if _, err := q.InsertOrderLineUnit(ctx, store.InsertOrderLineUnitParams{
				ID: rowID, BusinessID: d.BusinessID, OrderID: p.OrderID, OrderLineID: l.LineID, VariantID: line.VariantID,
				UnitID: unitID, UnitName: name, UnitFactorMilli: factor, ExpectedPrice: pgtype.Int8{Int64: expected, Valid: true}, PriceMatches: ok,
				CreatedBy: uuid.NullUUID{UUID: m.ActorID, Valid: m.ActorID != uuid.Nil}, CreatedAt: m.CreatedAt,
			}); err != nil {
				return syncapi.Verdict{}, fmt.Errorf("units: insert line unit: %w", err)
			}
		}
		at := m.CreatedAt
		if o.ClosedAt != nil {
			at = *o.ClosedAt
		}
		if err := takeSale(ctx, tx, rec, d.BusinessID, p.OrderID,
			uuid.NullUUID{UUID: m.ActorID, Valid: m.ActorID != uuid.Nil}, uuid.NullUUID{UUID: d.ID, Valid: true}, at); err != nil {
			return syncapi.Verdict{}, err
		}
		return verdict, nil
	})
}

// expectedPrice is what the server's own rules allow as the unit price of the line, and whether the line carries
// it. For an extra unit: the tier for the line's quantity, else the unit's price (the outlet's own price when it has one), exactly. For the base unit: the
// variant price or a tier the quantity reaches (checked only when the variant has base tiers; the base price may
// also be an outlet or customer-type price, which this module does not know). An unknown or archived unit, or a
// factor that differs from the server's, is never verified.
func expectedPrice(ctx context.Context, q *store.Queries, businessID, outletID uuid.UUID, line store.OrderLineForUnitsRow, unitID *uuid.UUID, factorMilli int64) (int64, bool, error) {
	conf, err := loadConfigs(ctx, q, businessID, []uuid.UUID{line.VariantID})
	if err != nil {
		return 0, false, err
	}
	c := conf[line.VariantID]
	if unitID == nil {
		base, err := q.VariantPrice(ctx, store.VariantPriceParams{BusinessID: businessID, ID: line.VariantID})
		if err != nil {
			return 0, false, fmt.Errorf("units: variant price: %w", err)
		}
		tiers := toTiers(c.BaseTiers)
		expected := TierPrice(base, tiers, line.QtyMilli)
		if factorMilli != 1000 {
			return expected, false, nil
		}
		if len(tiers) == 0 {
			return expected, true, nil
		}
		return expected, line.UnitPrice == base || line.UnitPrice == expected, nil
	}
	for _, u := range c.Units {
		if u.ID != *unitID {
			continue
		}
		unitPrice := u.Price
		for _, op := range u.OutletPrices { // the outlet that made the sale may sell the unit at its own price
			if op.OutletID == outletID {
				unitPrice = op.Price
			}
		}
		expected := TierPrice(unitPrice, toTiers(u.Tiers), line.QtyMilli)
		return expected, line.UnitPrice == expected && factorMilli == u.FactorMilli, nil
	}
	return line.UnitPrice, false, nil
}

func toTiers(in []api.Tier) []Tier {
	out := make([]Tier, 0, len(in))
	for _, t := range in {
		out = append(out, Tier{MinQtyMilli: t.MinQtyMilli, Price: t.Price})
	}
	return out
}

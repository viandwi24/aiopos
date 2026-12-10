package imei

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
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/modules/imei/api"
	"pos/api/internal/modules/imei/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/events"
	"pos/api/internal/platform/tenant"
)

func reject(code, title, format string, args ...any) *apperr.Error {
	return apperr.New(apperr.KindUnprocessable, code, title).WithDetail(format, args...)
}

const (
	maxLines         = 500
	maxSerialsInLine = 200
)

type linesPayload struct {
	OrderID uuid.UUID `json:"order_id"`
	Lines   []struct {
		LineID  uuid.UUID `json:"line_id"`
		Serials []string  `json:"serials"`
	} `json:"lines"`
}

func paid(status string) bool {
	return status == "paid" || status == "partially_refunded" || status == "refunded"
}

// Lines is the handler of the mutation retail.imei.lines: the cashier names the serials of each serialized line of a
// sale that is already on the server (pushed right after order.complete). Each named unit moves to sold under a row
// lock, so two sales of one number cannot both win; the loser is stored as a fact (imei_order_lines ok=false) and the
// mutation is flagged imei_unavailable for the owner to review. A serialized line with fewer serials than its quantity
// is flagged imei_missing. The sale itself is never refused: the goods are already gone. Idempotent per line and serial.
func Lines(modules platform.Modules) syncapi.Handler {
	return syncapi.HandlerFunc(func(ctx context.Context, tx pgx.Tx, d syncapi.Device, m syncapi.Mutation) (syncapi.Verdict, error) {
		var p linesPayload
		if err := json.Unmarshal(m.Payload, &p); err != nil || p.OrderID == uuid.Nil || len(p.Lines) > maxLines {
			return syncapi.Verdict{}, reject(api.RejectInvalidPayload, "Isi nomor tidak valid", "Butuh order_id dan paling banyak %d baris.", maxLines)
		}
		for _, l := range p.Lines {
			if l.LineID == uuid.Nil || len(l.Serials) > maxSerialsInLine {
				return syncapi.Verdict{}, reject(api.RejectInvalidPayload, "Isi nomor tidak valid", "Baris %s: id atau jumlah nomor salah.", l.LineID)
			}
		}
		on, err := modules.ActiveKeys(tenant.WithBusiness(ctx, d.BusinessID), tx)
		if err != nil {
			return syncapi.Verdict{}, err
		}
		if !on[api.Key] {
			return syncapi.Verdict{}, reject(api.RejectModuleInactive, "Modul IMEI tidak aktif", "Modul IMEI dan nomor seri mati; nomor tidak dicatat.")
		}
		q := store.New(tx)
		o, err := q.OrderForImei(ctx, store.OrderForImeiParams{BusinessID: d.BusinessID, ID: p.OrderID})
		if errors.Is(err, pgx.ErrNoRows) {
			return syncapi.Verdict{}, reject(api.RejectUnknownOrder, "Pesanan tidak ada di server",
				"Pesanan %s belum atau tidak tersimpan di server; nomor tidak dicatat.", p.OrderID)
		}
		if err != nil {
			return syncapi.Verdict{}, err
		}
		if !paid(o.Status) {
			return syncapi.Verdict{}, reject(api.RejectUnknownOrder, "Pesanan belum dibayar", "Pesanan %s berstatus %s; nomor hanya dicatat untuk pesanan yang dibayar.", p.OrderID, o.Status)
		}
		at := m.CreatedAt
		if o.ClosedAt != nil {
			at = *o.ClosedAt
		}
		actor := uuid.NullUUID{UUID: m.ActorID, Valid: m.ActorID != uuid.Nil}
		device := uuid.NullUUID{UUID: d.ID, Valid: true}
		unavailable, extra := false, false
		for _, l := range p.Lines {
			line, err := q.OrderLineForImei(ctx, store.OrderLineForImeiParams{BusinessID: d.BusinessID, ID: l.LineID})
			if errors.Is(err, pgx.ErrNoRows) || (err == nil && line.OrderID != p.OrderID) {
				return syncapi.Verdict{}, reject(api.RejectUnknownLine, "Baris bukan milik pesanan", "Baris %s bukan baris pesanan %s.", l.LineID, p.OrderID)
			}
			if err != nil {
				return syncapi.Verdict{}, err
			}
			named, err := q.CountNamedSerials(ctx, store.CountNamedSerialsParams{BusinessID: d.BusinessID, OrderLineID: line.ID})
			if err != nil {
				return syncapi.Verdict{}, fmt.Errorf("imei: named: %w", err)
			}
			capUnits := int(line.QtyMilli / 1000)
			if capUnits < 1 {
				capUnits = 1
			}
			seen := map[string]bool{}
			for _, raw := range l.Serials {
				serial := Normalize(raw)
				if serial == "" || len(serial) > 64 || seen[serial] {
					continue
				}
				seen[serial] = true
				if done, err := q.OrderSerialRecorded(ctx, store.OrderSerialRecordedParams{BusinessID: d.BusinessID, OrderLineID: line.ID, Serial: serial}); err != nil {
					return syncapi.Verdict{}, fmt.Errorf("imei: recorded: %w", err)
				} else if done {
					continue // a resend
				}
				if int(named) >= capUnits {
					extra = true // more serials than the line's quantity: not recorded, not locked
					continue
				}
				named++
				bad, err := sellOne(ctx, q, d, p.OrderID, line, serial, o.OutletID, at, actor, device)
				if err != nil {
					return syncapi.Verdict{}, err
				}
				unavailable = unavailable || bad
			}
		}
		serialized, err := q.SerializedLinesOfOrder(ctx, store.SerializedLinesOfOrderParams{BusinessID: d.BusinessID, OrderID: p.OrderID})
		if err != nil {
			return syncapi.Verdict{}, fmt.Errorf("imei: serialized lines: %w", err)
		}
		missing := false
		for _, l := range serialized {
			if int64(l.Named)*1000 != l.QtyMilli {
				missing = true
			}
		}
		// Every problem is reported; several are joined in one code, most serious first.
		var codes []string
		if unavailable {
			codes = append(codes, api.ReviewUnavailable)
		}
		if missing {
			codes = append(codes, api.ReviewMissing)
		}
		if extra {
			codes = append(codes, api.ReviewExtra)
		}
		if len(codes) == 0 {
			return syncapi.Verdict{}, nil
		}
		return syncapi.Verdict{NeedsReview: true, Code: strings.Join(codes, ",")}, nil
	})
}

// sellOne records one named serial of a line. It reports true when the serial was not available.
func sellOne(ctx context.Context, q *store.Queries, d syncapi.Device, orderID uuid.UUID, line store.OrderLineForImeiRow,
	serial string, outletID uuid.UUID, at time.Time, actor, device uuid.NullUUID) (bool, error) {
	done, err := q.OrderSerialRecorded(ctx, store.OrderSerialRecordedParams{BusinessID: d.BusinessID, OrderLineID: line.ID, Serial: serial})
	if err != nil {
		return false, fmt.Errorf("imei: recorded: %w", err)
	}
	if done {
		return false, nil // a resend
	}
	recID, err := newID()
	if err != nil {
		return false, err
	}
	rec := store.InsertOrderSerialParams{
		ID: recID, BusinessID: d.BusinessID, OrderID: orderID, OrderLineID: line.ID, VariantID: line.VariantID, Serial: serial,
		Ok: true, CreatedBy: actor, CreatedAt: at,
	}
	u, err := q.LockUnitBySerial(ctx, store.LockUnitBySerialParams{BusinessID: d.BusinessID, Serial: serial})
	problem := ""
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		problem = "unknown_serial"
	case err != nil:
		return false, fmt.Errorf("imei: lock %s: %w", serial, err)
	case u.VariantID != line.VariantID:
		problem = "wrong_variant"
		rec.UnitID = uuid.NullUUID{UUID: u.ID, Valid: true}
	case u.Status == api.StatusSold:
		problem = "unavailable"
		rec.UnitID = uuid.NullUUID{UUID: u.ID, Valid: true}
	default:
		rec.UnitID = uuid.NullUUID{UUID: u.ID, Valid: true}
	}
	if problem == "" {
		n, err := q.MarkUnitSold(ctx, store.MarkUnitSoldParams{
			BusinessID: d.BusinessID, ID: u.ID, OrderID: uuid.NullUUID{UUID: orderID, Valid: true},
			OrderLineID: uuid.NullUUID{UUID: line.ID, Valid: true}, SoldAt: &at,
		})
		if err != nil {
			return false, fmt.Errorf("imei: mark sold: %w", err)
		}
		if n == 0 {
			problem = "unavailable"
		}
	}
	if problem != "" {
		rec.Ok, rec.Problem = false, pgtype.Text{String: problem, Valid: true}
	}
	if _, err := q.InsertOrderSerial(ctx, rec); err != nil {
		return false, fmt.Errorf("imei: record serial: %w", err)
	}
	if !rec.UnitID.Valid {
		return true, nil
	}
	evID, err := newID()
	if err != nil {
		return false, err
	}
	event, note := "sold", pgtype.Text{}
	if problem != "" {
		event, note = "conflict", pgtype.Text{String: "Penjualan ditolak: " + problem, Valid: true}
	}
	if err := q.InsertEvent(ctx, store.InsertEventParams{
		ID: evID, BusinessID: d.BusinessID, UnitID: rec.UnitID.UUID, Event: event, OrderID: uuid.NullUUID{UUID: orderID, Valid: true},
		OrderLineID: uuid.NullUUID{UUID: line.ID, Valid: true}, OutletID: uuid.NullUUID{UUID: outletID, Valid: true}, Note: note,
		ActorID: actor, DeviceID: device, CreatedAt: at,
	}); err != nil {
		return false, fmt.Errorf("imei: event: %w", err)
	}
	if problem == "" {
		if err := freeIfRefunded(ctx, q, d, orderID, line.ID, u.ID, u.OutletID, at, actor, device); err != nil {
			return false, err
		}
		if err := unitChanged(ctx, q, d.BusinessID, u.ID, u.OutletID, "upsert"); err != nil {
			return false, err
		}
	}
	return problem != "", nil
}

// freeIfRefunded handles "refund first, serials later": when the line was refunded before its serials arrived, the
// refund found no sold unit, so the unit just sold goes straight back to returned under the first refund of the line
// that still has an open slot (refunded units minus units freed for it). Idempotent: a slot is used once.
func freeIfRefunded(ctx context.Context, q *store.Queries, d syncapi.Device, orderID, lineID, unitID, outletID uuid.UUID,
	at time.Time, actor, device uuid.NullUUID) error {
	slots, err := q.RefundSlotsOfLine(ctx, store.RefundSlotsOfLineParams{BusinessID: d.BusinessID, OrderLineID: lineID})
	if err != nil {
		return fmt.Errorf("imei: refund slots: %w", err)
	}
	for _, s := range slots {
		if s.Freed >= s.Units {
			continue
		}
		n, err := q.MarkUnitFree(ctx, store.MarkUnitFreeParams{BusinessID: d.BusinessID, ID: unitID, FromStatus: api.StatusSold, ToStatus: api.StatusReturned})
		if err != nil {
			return fmt.Errorf("imei: free late: %w", err)
		}
		if n == 0 {
			return nil
		}
		evID, err := newID()
		if err != nil {
			return err
		}
		if err := q.InsertEvent(ctx, store.InsertEventParams{
			ID: evID, BusinessID: d.BusinessID, UnitID: unitID, Event: "returned", OrderID: uuid.NullUUID{UUID: orderID, Valid: true},
			OrderLineID: uuid.NullUUID{UUID: lineID, Valid: true}, RefundID: uuid.NullUUID{UUID: s.RefundID, Valid: true},
			OutletID: uuid.NullUUID{UUID: outletID, Valid: true}, ActorID: actor, DeviceID: device, CreatedAt: at,
		}); err != nil {
			return fmt.Errorf("imei: event: %w", err)
		}
		return nil
	}
	return nil
}

type refundPayload struct {
	RefundID uuid.UUID `json:"refund_id"`
}

// refundHandler frees the serials of a refund.created: for each refunded line, as many sold units as the refunded
// quantity (whole units), the last sold first, go back to returned. A refund does not name serials, so which units
// come back is decided here; the owner can correct one with the action "return". Idempotent per refund.
func refundHandler(ctx context.Context, tx pgx.Tx, ev events.Event) error {
	var p refundPayload
	if err := json.Unmarshal(ev.Payload, &p); err != nil || p.RefundID == uuid.Nil {
		return fmt.Errorf("imei: payload of %s %s: %w", ev.Type, ev.ID, err)
	}
	q := store.New(tx)
	done, err := q.RefundAlreadyFreed(ctx, store.RefundAlreadyFreedParams{BusinessID: ev.BusinessID, RefundID: uuid.NullUUID{UUID: p.RefundID, Valid: true}})
	if err != nil {
		return fmt.Errorf("imei: refund freed: %w", err)
	}
	if done {
		return nil
	}
	r, err := q.RefundForImei(ctx, store.RefundForImeiParams{BusinessID: ev.BusinessID, ID: p.RefundID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("imei: refund %s: %w", p.RefundID, err)
	}
	lines, err := q.RefundLinesForImei(ctx, store.RefundLinesForImeiParams{BusinessID: ev.BusinessID, RefundID: r.ID})
	if err != nil {
		return fmt.Errorf("imei: refund lines %s: %w", r.ID, err)
	}
	for _, l := range lines {
		want := int(l.QtyMilli / 1000)
		if want < 1 {
			continue
		}
		units, err := q.SoldUnitsOfLine(ctx, store.SoldUnitsOfLineParams{BusinessID: ev.BusinessID, OrderLineID: uuid.NullUUID{UUID: l.OrderLineID, Valid: true}})
		if err != nil {
			return fmt.Errorf("imei: sold units of %s: %w", l.OrderLineID, err)
		}
		for i, u := range units {
			if i >= want {
				break
			}
			n, err := q.MarkUnitFree(ctx, store.MarkUnitFreeParams{BusinessID: ev.BusinessID, ID: u.ID, FromStatus: api.StatusSold, ToStatus: api.StatusReturned})
			if err != nil {
				return fmt.Errorf("imei: free %s: %w", u.Serial, err)
			}
			if n == 0 {
				continue
			}
			evID, err := newID()
			if err != nil {
				return err
			}
			if err := q.InsertEvent(ctx, store.InsertEventParams{
				ID: evID, BusinessID: ev.BusinessID, UnitID: u.ID, Event: "returned", OrderID: uuid.NullUUID{UUID: r.OrderID, Valid: true},
				OrderLineID: uuid.NullUUID{UUID: l.OrderLineID, Valid: true}, RefundID: uuid.NullUUID{UUID: r.ID, Valid: true},
				OutletID: uuid.NullUUID{UUID: u.OutletID, Valid: true}, ActorID: ev.ActorID, DeviceID: ev.DeviceID, CreatedAt: ev.OccurredAt,
			}); err != nil {
				return fmt.Errorf("imei: event: %w", err)
			}
			if err := unitChanged(ctx, q, ev.BusinessID, u.ID, u.OutletID, "upsert"); err != nil {
				return err
			}
		}
	}
	return nil
}

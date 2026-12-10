package commission

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	platform "pos/api/internal/core/platform/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/modules/commission/api"
	"pos/api/internal/modules/commission/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/tenant"
)

func restaffOutKey(line uuid.UUID) string { return "restaff-out:" + line.String() }
func restaffInKey(line uuid.UUID) string  { return "restaff-in:" + line.String() }

func reject(code, title, format string, args ...any) *apperr.Error {
	return apperr.New(apperr.KindUnprocessable, code, title).WithDetail(format, args...)
}

type linesPayload struct {
	OrderID uuid.UUID `json:"order_id"`
	Lines   []struct {
		LineID  uuid.UUID `json:"line_id"`
		StaffID uuid.UUID `json:"staff_id"`
	} `json:"lines"`
}

// Lines is the handler of the mutation staff.commission.lines: the cashier names the staff member who did each
// line of a sale already on the server (sent right after order.complete). The choice is recorded once per line
// (append-only) and the commission of the line goes to that member. Idempotent on the order line: a line that was
// named before keeps its first answer.
//
// The paid event and this mutation can arrive in either order. If the sale was counted already, the line is
// moved by correction rows (a take-back from whoever got it and a new credit, both new rows, never an edit); if it
// was not, the line is credited here and the event later finds it done.
func Lines(modules platform.Modules) syncapi.Handler {
	return syncapi.HandlerFunc(func(ctx context.Context, tx pgx.Tx, d syncapi.Device, m syncapi.Mutation) (syncapi.Verdict, error) {
		var p linesPayload
		if err := json.Unmarshal(m.Payload, &p); err != nil || p.OrderID == uuid.Nil || len(p.Lines) < 1 || len(p.Lines) > 500 {
			return syncapi.Verdict{}, reject(api.RejectInvalidPayload, "Isi staf per baris tidak valid", "Butuh order_id dan 1 sampai 500 baris.")
		}
		for _, l := range p.Lines {
			if l.LineID == uuid.Nil || l.StaffID == uuid.Nil {
				return syncapi.Verdict{}, reject(api.RejectInvalidPayload, "Isi staf per baris tidak valid", "Setiap baris butuh line_id dan staff_id.")
			}
		}
		on, err := modules.ActiveKeys(tenant.WithBusiness(ctx, d.BusinessID), tx)
		if err != nil {
			return syncapi.Verdict{}, err
		}
		if !on[api.Key] {
			return syncapi.Verdict{}, reject(api.RejectModuleInactive, "Modul komisi staf tidak aktif", "Modul Komisi staf mati; staf per baris tidak dicatat.")
		}
		q := store.New(tx)
		o, err := q.OrderForCommission(ctx, store.OrderForCommissionParams{BusinessID: d.BusinessID, ID: p.OrderID})
		if errors.Is(err, pgx.ErrNoRows) {
			return syncapi.Verdict{}, reject(api.RejectUnknownOrder, "Pesanan tidak ada di server", "Pesanan %s belum atau tidak tersimpan di server.", p.OrderID)
		}
		if err != nil {
			return syncapi.Verdict{}, err
		}
		if o.OutletID != d.OutletID {
			return syncapi.Verdict{}, reject(api.RejectWrongScope, "Pesanan outlet lain", "Pesanan %s milik outlet lain.", p.OrderID)
		}
		named := map[uuid.UUID]bool{}
		for _, l := range p.Lines {
			if _, err := q.LineForStaff(ctx, store.LineForStaffParams{BusinessID: d.BusinessID, ID: l.LineID, OrderID: p.OrderID}); errors.Is(err, pgx.ErrNoRows) {
				return syncapi.Verdict{}, reject(api.RejectUnknownLine, "Baris bukan milik pesanan", "Baris %s bukan baris pesanan %s.", l.LineID, p.OrderID)
			} else if err != nil {
				return syncapi.Verdict{}, err
			}
			ok, err := q.MembershipExists(ctx, store.MembershipExistsParams{BusinessID: d.BusinessID, ID: l.StaffID})
			if err != nil {
				return syncapi.Verdict{}, err
			}
			if !ok {
				return syncapi.Verdict{}, reject(api.RejectUnknownStaff, "Staf tidak dikenal", "Staf %s bukan anggota usaha ini.", l.StaffID)
			}
			id, err := uuid.NewV7()
			if err != nil {
				return syncapi.Verdict{}, err
			}
			if _, err := q.InsertLineStaff(ctx, store.InsertLineStaffParams{
				ID: id, BusinessID: d.BusinessID, OrderID: p.OrderID, OrderLineID: l.LineID, MembershipID: l.StaffID,
				CreatedBy: uuid.NullUUID{UUID: m.ActorID, Valid: m.ActorID != uuid.Nil},
			}); err != nil {
				return syncapi.Verdict{}, fmt.Errorf("commission: insert line staff: %w", err)
			}
			named[l.LineID] = true
		}
		if o.Status == "voided" || o.Status == "open" {
			return syncapi.Verdict{}, nil // not a sale (yet); the paid event reads the names when it comes
		}
		// What counts is what was recorded first, not what this repeat said.
		assigned, err := q.LineStaffOfOrder(ctx, store.LineStaffOfOrderParams{BusinessID: d.BusinessID, OrderID: p.OrderID})
		if err != nil {
			return syncapi.Verdict{}, err
		}
		holder := map[uuid.UUID]uuid.UUID{}
		for _, a := range assigned {
			holder[a.OrderLineID] = a.MembershipID
		}
		for line := range named {
			if err := moveLine(ctx, q, d.BusinessID, o, p.OrderID, line, holder[line]); err != nil {
				return syncapi.Verdict{}, err
			}
		}
		return syncapi.Verdict{}, nil
	})
}

// moveLine makes the commission of a sold line belong to staff. No sale row yet: credit the line (the paid
// event, if it comes later, finds it done). A sale row of someone else: take it back and credit staff with new
// rows. Done already (a row of staff holds it, or a take-back exists): nothing.
func moveLine(ctx context.Context, q *store.Queries, businessID uuid.UUID, o store.OrderForCommissionRow, orderID, line, staff uuid.UUID) error {
	rows, err := q.SaleRowsOfLine(ctx, store.SaleRowsOfLineParams{BusinessID: businessID, OrderLineID: line})
	if err != nil {
		return fmt.Errorf("rows of %s: %w", line, err)
	}
	if len(rows) == 0 {
		return creditOrder(ctx, q, businessID, o, orderID, o.SoldAt, map[uuid.UUID]bool{line: true})
	}
	var sale *store.SaleRowsOfLineRow
	var holder uuid.UUID
	for i := range rows {
		switch rows[i].SourceKey {
		case saleKey(line):
			sale = &rows[i]
			if holder == uuid.Nil {
				holder = rows[i].MembershipID
			}
		case restaffInKey(line):
			holder = rows[i].MembershipID
		case restaffOutKey(line):
			return nil // moved once already; the first answer stands
		}
	}
	if sale == nil || holder == staff {
		return nil
	}
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	if _, err := q.InsertLedger(ctx, store.InsertLedgerParams{
		ID: id, BusinessID: businessID, OutletID: sale.OutletID, MembershipID: sale.MembershipID, OrderID: orderID, OrderLineID: line,
		BaseAmount: -sale.BaseAmount, RateBp: sale.RateBp, Amount: -sale.Amount, OccurredAt: sale.OccurredAt, SourceKey: restaffOutKey(line),
	}); err != nil {
		return fmt.Errorf("take back %s: %w", line, err)
	}
	date, err := q.BusinessLocalDate(ctx, store.BusinessLocalDateParams{Instant: sale.OccurredAt, BusinessID: businessID})
	if err != nil {
		return err
	}
	g, err := q.ActiveMembership(ctx, store.ActiveMembershipParams{BusinessID: businessID, MembershipID: staff, OnDate: date})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	rates, err := loadRates(ctx, q, businessID, g.GroupID, g.RateBp)
	if err != nil {
		return err
	}
	l, err := q.LineForStaff(ctx, store.LineForStaffParams{BusinessID: businessID, ID: line, OrderID: orderID})
	if err != nil {
		return err
	}
	rate := rates.Resolve(l.ProductID, l.CategoryID)
	amount := Commission(sale.BaseAmount, rate)
	if amount == 0 {
		return nil
	}
	id, err = uuid.NewV7()
	if err != nil {
		return err
	}
	if _, err := q.InsertLedger(ctx, store.InsertLedgerParams{
		ID: id, BusinessID: businessID, OutletID: sale.OutletID, MembershipID: staff, OrderID: orderID, OrderLineID: line,
		BaseAmount: sale.BaseAmount, RateBp: rate, Amount: amount, OccurredAt: sale.OccurredAt, SourceKey: restaffInKey(line),
	}); err != nil {
		return fmt.Errorf("credit %s: %w", line, err)
	}
	return nil
}

// creditRowOfLine is who holds the commission of a sold line now, for a refund to take it back from: the member
// a correction moved it to, else the sale row. pgx.ErrNoRows when nobody holds it.
func creditRowOfLine(ctx context.Context, q *store.Queries, businessID, line uuid.UUID) (store.SaleRowOfLineRow, error) {
	if in, err := q.SaleRowOfLine(ctx, store.SaleRowOfLineParams{BusinessID: businessID, SourceKey: restaffInKey(line)}); err == nil {
		return in, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return in, err
	}
	if _, err := q.SaleRowOfLine(ctx, store.SaleRowOfLineParams{BusinessID: businessID, SourceKey: restaffOutKey(line)}); err == nil {
		return store.SaleRowOfLineRow{}, pgx.ErrNoRows // taken back and nobody got it
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return store.SaleRowOfLineRow{}, err
	}
	return q.SaleRowOfLine(ctx, store.SaleRowOfLineParams{BusinessID: businessID, SourceKey: saleKey(line)})
}

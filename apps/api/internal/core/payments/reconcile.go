// Reconciliation (PKG-03): the match of POS intents with provider settlement lines, the settlement report
// and the notes that settle a difference. Nothing here changes a payment or an intent.

package payments

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/payments/api"
	"pos/api/internal/core/payments/store"
	"pos/api/internal/platform/apperr"
)

var reconStatuses = map[string]bool{
	api.ReconMatched: true, api.ReconAmountMismatch: true, api.ReconMissingInPOS: true,
	api.ReconMissingInProvider: true, api.ReconUnsettled: true,
}

// dayBounds turns business-time calendar days into the [from, to) instants they cover.
func dayBounds(loc *time.Location, from, to *time.Time) (*time.Time, *time.Time) {
	var f, t *time.Time
	if from != nil {
		v := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, loc).UTC()
		f = &v
	}
	if to != nil {
		v := time.Date(to.Year(), to.Month(), to.Day()+1, 0, 0, 0, 0, loc).UTC()
		t = &v
	}
	return f, t
}

func optText(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }

func optDate(d pgtype.Date) *time.Time {
	if !d.Valid {
		return nil
	}
	t := d.Time
	return &t
}

func optInt(v pgtype.Int8) *int64 {
	if !v.Valid {
		return nil
	}
	n := v.Int64
	return &n
}

func optUUID(u uuid.NullUUID) *uuid.UUID {
	if !u.Valid {
		return nil
	}
	id := u.UUID
	return &id
}

func toReconRow(r store.PaymentReconciliation) api.ReconRow {
	return api.ReconRow{
		ProviderCode: r.ProviderCode, ProviderRef: r.ProviderRef, Status: r.Status, EventAt: r.EventAt,
		SettlementDate: optDate(r.SettlementDate), POSAmount: optInt(r.PosAmount), ProviderGross: optInt(r.ProviderGross),
		ProviderFee: optInt(r.ProviderFee), ProviderNet: optInt(r.ProviderNet), IntentID: optUUID(r.IntentID),
		OrderID: optUUID(r.OrderID), OutletID: optUUID(r.OutletID), PaymentID: optUUID(r.PaymentID),
	}
}

func (q reconQueryChecked) valid() error {
	if q.Status != "" && !reconStatuses[q.Status] {
		return apperr.ErrValidation.WithField("status", "invalid", "Status tidak dikenal.")
	}
	if q.From != nil && q.To != nil && q.To.Before(*q.From) {
		return apperr.ErrValidation.WithField("to", "before_from", "Tanggal akhir sebelum tanggal awal.")
	}
	return nil
}

type reconQueryChecked api.ReconQuery

// Reconcile implements api.Reconciliation.
func (s *IntentService) Reconcile(ctx context.Context, businessID uuid.UUID, q api.ReconQuery) (api.ReconPage, error) {
	if err := reconQueryChecked(q).valid(); err != nil {
		return api.ReconPage{}, err
	}
	if q.Limit <= 0 {
		q.Limit = api.DefaultReconPage
	}
	if q.Limit > api.MaxReconPage {
		q.Limit = api.MaxReconPage
	}
	if q.Offset < 0 {
		q.Offset = 0
	}
	var page api.ReconPage
	err := s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		sq := store.New(tx)
		loc, err := businessLocation(ctx, sq, businessID)
		if err != nil {
			return err
		}
		fromAt, toAt := dayBounds(loc, q.From, q.To)
		rows, err := sq.ListReconciliation(ctx, store.ListReconciliationParams{
			BusinessID: businessID, ProviderCode: optText(q.ProviderCode), Status: optText(q.Status),
			FromAt: fromAt, ToAt: toAt, Lim: int32(q.Limit), Off: int32(q.Offset),
		})
		if err != nil {
			return fmt.Errorf("list reconciliation: %w", err)
		}
		for _, r := range rows {
			item := toReconRow(store.PaymentReconciliation{
				BusinessID: r.BusinessID, ProviderCode: r.ProviderCode, ProviderRef: r.ProviderRef, Status: r.Status,
				EventAt: r.EventAt, SettlementDate: r.SettlementDate, ProviderGross: r.ProviderGross, ProviderFee: r.ProviderFee,
				ProviderNet: r.ProviderNet, PosAmount: r.PosAmount, IntentID: r.IntentID, OrderID: r.OrderID,
				OutletID: r.OutletID, PaymentID: r.PaymentID,
			})
			item.NoteCount = int(r.NoteCount)
			if r.NoteCount > 0 {
				item.LastNote = r.LastNote
				at := r.LastNoteAt
				item.LastNoteAt = &at
			}
			page.Items = append(page.Items, item)
			page.Total = r.Total
		}
		sum, err := sq.ReconciliationSummary(ctx, store.ReconciliationSummaryParams{
			BusinessID: businessID, ProviderCode: optText(q.ProviderCode), FromAt: fromAt, ToAt: toAt})
		if err != nil {
			return fmt.Errorf("reconciliation summary: %w", err)
		}
		for _, x := range sum {
			page.Summary = append(page.Summary, api.StatusSummary{Status: x.Status, Count: x.N, Amount: x.Amount})
		}
		return nil
	})
	return page, err
}

// Report implements api.Reconciliation: expected (POS) against received (provider) per settlement date.
func (s *IntentService) Report(ctx context.Context, businessID uuid.UUID, providerCode string, from, to *time.Time) (api.SettlementReport, error) {
	if from != nil && to != nil && to.Before(*from) {
		return api.SettlementReport{}, apperr.ErrValidation.WithField("to", "before_from", "Tanggal akhir sebelum tanggal awal.")
	}
	var rep api.SettlementReport
	err := s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		p := store.SettlementByDateParams{BusinessID: businessID, ProviderCode: optText(providerCode)}
		if from != nil {
			p.FromDate = pgtype.Date{Time: *from, Valid: true}
		}
		if to != nil {
			p.ToDate = pgtype.Date{Time: *to, Valid: true}
		}
		rows, err := q.SettlementByDate(ctx, p)
		if err != nil {
			return fmt.Errorf("settlement by date: %w", err)
		}
		for _, r := range rows {
			rep.Days = append(rep.Days, api.SettlementDay{ProviderCode: r.ProviderCode, SettlementDate: r.SettlementDate.Time,
				Count: r.TxCount, POSAmount: r.PosAmount, Gross: r.Gross, Fee: r.Fee, Net: r.Net, Difference: r.Gross - r.PosAmount,
				Matched: r.Matched, AmountMismatch: r.AmountMismatch, MissingInPOS: r.MissingInPos})
		}
		open, err := q.SettlementOpen(ctx, store.SettlementOpenParams{BusinessID: businessID, ProviderCode: optText(providerCode)})
		if err != nil {
			return fmt.Errorf("settlement open: %w", err)
		}
		for _, o := range open {
			rep.Open = append(rep.Open, api.OpenItem{ProviderCode: o.ProviderCode, Status: o.Status, Count: o.N, Amount: o.Amount})
		}
		return nil
	})
	return rep, err
}

// AddNote implements api.Reconciliation: the resolution of a difference is a new row, never a change.
func (s *IntentService) AddNote(ctx context.Context, businessID uuid.UUID, in api.NoteInput, by api.Actor) (api.Note, error) {
	if !by.MembershipID.Valid {
		return api.Note{}, api.ErrReconActorRequired
	}
	if n := len([]rune(strings.TrimSpace(in.Note))); n < 1 || n > api.MaxNoteLength {
		return api.Note{}, apperr.ErrValidation.WithField("note", "length", "Catatan wajib, paling panjang 200 karakter.")
	}
	note := strings.TrimSpace(in.Note)
	if in.ID == uuid.Nil {
		in.ID, _ = uuid.NewV7()
	}
	var out api.Note
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		row, err := q.GetReconciliationRow(ctx, store.GetReconciliationRowParams{BusinessID: businessID, ProviderCode: in.ProviderCode, ProviderRef: in.ProviderRef})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrReconNotFound
		}
		if err != nil {
			return fmt.Errorf("read reconciliation row: %w", err)
		}
		// The same note sent again (a retry with its id) gets the first answer back, not a conflict.
		if old, err := q.GetReconciliationNote(ctx, store.GetReconciliationNoteParams{BusinessID: businessID, ID: in.ID}); err == nil {
			if old.ProviderCode != in.ProviderCode || old.ProviderRef != in.ProviderRef || old.Note != note {
				return apperr.New(apperr.KindConflict, "reconciliation_note_conflict", "ID catatan sudah dipakai")
			}
			out = api.Note{ID: old.ID, ProviderCode: old.ProviderCode, ProviderRef: old.ProviderRef, Status: old.Status, Note: old.Note,
				CreatedBy: old.CreatedBy, CreatedAt: old.CreatedAt}
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("read note: %w", err)
		}
		// A link must name what the row itself holds: a note cannot be pinned to some other transaction.
		if !sameLink(in.IntentID, row.IntentID) || !sameLink(in.PaymentID, row.PaymentID) || !sameLink(in.OrderID, row.OrderID) {
			return api.ErrReconLinkInvalid
		}
		p := store.InsertReconciliationNoteParams{ID: in.ID, BusinessID: businessID, ProviderCode: in.ProviderCode,
			ProviderRef: in.ProviderRef, Status: row.Status, Note: note, CreatedBy: by.MembershipID.UUID}
		if in.IntentID != nil {
			p.IntentID = uuid.NullUUID{UUID: *in.IntentID, Valid: true}
		}
		if in.PaymentID != nil {
			p.PaymentID = uuid.NullUUID{UUID: *in.PaymentID, Valid: true}
		}
		if in.OrderID != nil {
			p.OrderID = uuid.NullUUID{UUID: *in.OrderID, Valid: true}
		}
		if err := q.InsertReconciliationNote(ctx, p); err != nil {
			var pg *pgconn.PgError
			if errors.As(err, &pg) && pg.Code == "23503" {
				return api.ErrReconLinkInvalid
			}
			if errors.As(err, &pg) && pg.Code == "23505" {
				return apperr.New(apperr.KindConflict, "reconciliation_note_conflict", "ID catatan sudah dipakai")
			}
			return fmt.Errorf("insert note: %w", err)
		}
		raw, _ := json.Marshal(map[string]any{"provider_code": in.ProviderCode, "provider_ref": in.ProviderRef, "status": row.Status})
		if err := q.InsertAuditLog(ctx, store.InsertAuditLogParams{
			BusinessID: businessID, ActorMembershipID: by.MembershipID, ActorUserID: by.UserID, Action: api.AuditReconciliationNoted,
			TargetType: pgtype.Text{String: "payment_reconciliation_note", Valid: true}, TargetID: uuid.NullUUID{UUID: in.ID, Valid: true}, Data: raw,
		}); err != nil {
			return fmt.Errorf("audit: %w", err)
		}
		out = api.Note{ID: in.ID, ProviderCode: in.ProviderCode, ProviderRef: in.ProviderRef, Status: row.Status, Note: note,
			CreatedBy: by.MembershipID.UUID, CreatedAt: time.Now().UTC()}
		return nil
	})
	return out, err
}

// sameLink is true when the id a caller sent equals what the row holds (nothing sent: always fine).
func sameLink(sent *uuid.UUID, have uuid.NullUUID) bool {
	return sent == nil || (have.Valid && have.UUID == *sent)
}

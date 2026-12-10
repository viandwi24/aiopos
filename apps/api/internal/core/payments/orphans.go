package payments

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/payments/api"
	"pos/api/internal/core/payments/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/events"
)

func orphanReason(r store.PaymentIntent) string {
	switch {
	case r.LateCapture:
		return api.OrphanPaidAfterClose
	case r.CapturedAmount.Valid && r.CapturedAmount.Int64 != r.Amount:
		return api.OrphanAmountMismatch
	default:
		return api.OrphanNotAttached
	}
}

func (s *IntentService) isOrphan(r store.PaymentIntent) bool {
	if r.Status != api.IntentCaptured || r.PaymentID.Valid {
		return false
	}
	if r.LateCapture || r.CapturedAmount.Int64 != r.Amount {
		return true
	}
	return r.CapturedAt != nil && r.CapturedAt.Before(s.opt.Now().Add(-s.opt.OrphanAfter))
}

func (s *IntentService) Orphans(ctx context.Context, businessID uuid.UUID, outlets []uuid.UUID, resolved bool) ([]api.Orphan, error) {
	var out []api.Orphan
	err := s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		if resolved {
			rows, err := q.ListResolvedOrphans(ctx, store.ListResolvedOrphansParams{BusinessID: businessID, OutletIds: outlets})
			if err != nil {
				return fmt.Errorf("list resolved orphans: %w", err)
			}
			out = make([]api.Orphan, 0, len(rows))
			for _, r := range rows {
				out = append(out, api.Orphan{Intent: toIntent(r.PaymentIntent), Reason: orphanReason(r.PaymentIntent),
					Resolution: resolution(r.Action, r.ResolvedOrderID, r.ResolvedPaymentID, r.Note, r.ResolvedBy, r.ResolvedAt)})
			}
			return nil
		}
		before := s.opt.Now().Add(-s.opt.OrphanAfter)
		rows, err := q.ListUnresolvedOrphans(ctx, store.ListUnresolvedOrphansParams{BusinessID: businessID, UnattachedBefore: &before, OutletIds: outlets})
		if err != nil {
			return fmt.Errorf("list orphans: %w", err)
		}
		out = make([]api.Orphan, 0, len(rows))
		for _, r := range rows {
			out = append(out, api.Orphan{Intent: toIntent(r), Reason: orphanReason(r)})
		}
		return nil
	})
	return out, err
}

func resolution(action string, order, payment uuid.NullUUID, note pgtype.Text, by uuid.UUID, at time.Time) *api.Resolution {
	res := &api.Resolution{Action: action, Note: note.String, ResolvedBy: by, ResolvedAt: at}
	if order.Valid {
		v := order.UUID
		res.OrderID = &v
	}
	if payment.Valid {
		v := payment.UUID
		res.PaymentID = &v
	}
	return res
}

func checkNote(note string, required bool) (string, error) {
	note = strings.TrimSpace(note)
	if utf8.RuneCountInString(note) > api.MaxNoteLength || (required && note == "") {
		return "", apperr.ErrValidation.WithField("note", "invalid", fmt.Sprintf("Catatan wajib diisi, paling panjang %d karakter.", api.MaxNoteLength))
	}
	return note, nil
}

func (s *IntentService) lockOrphan(ctx context.Context, q *store.Queries, businessID, intentID uuid.UUID, scope auth.OutletScope) (store.PaymentIntent, error) {
	r, err := q.GetIntentForUpdate(ctx, store.GetIntentForUpdateParams{BusinessID: businessID, ID: intentID})
	if errors.Is(err, pgx.ErrNoRows) {
		return r, api.ErrOrphanNotFound
	}
	if err != nil {
		return r, err
	}
	if err := scope.Check(r.OutletID); err != nil {
		return r, err
	}
	if _, err := q.GetResolution(ctx, store.GetResolutionParams{BusinessID: businessID, IntentID: intentID}); err == nil {
		return r, api.ErrOrphanResolved
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return r, err
	}
	if !s.isOrphan(r) {
		return r, api.ErrOrphanNotFound
	}
	return r, nil
}

func (s *IntentService) audit(ctx context.Context, q *store.Queries, businessID uuid.UUID, by api.Actor, action string, intentID uuid.UUID, data map[string]any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return q.InsertAuditLog(ctx, store.InsertAuditLogParams{
		BusinessID: businessID, ActorMembershipID: by.MembershipID, ActorUserID: by.UserID, Action: action,
		TargetType: pgtype.Text{String: "payment_intent", Valid: true}, TargetID: uuid.NullUUID{UUID: intentID, Valid: true}, Data: raw,
	})
}

func (s *IntentService) Link(ctx context.Context, businessID, intentID, orderID uuid.UUID, note string, scope auth.OutletScope, by api.Actor) (api.Orphan, error) {
	note, err := checkNote(note, false)
	if err != nil {
		return api.Orphan{}, err
	}
	if !by.MembershipID.Valid {
		return api.Orphan{}, apperr.ErrForbidden.WithDetail("Hanya anggota usaha yang bisa menyelesaikan pembayaran yatim.")
	}
	var out api.Orphan
	err = s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		r, err := s.lockOrphan(ctx, q, businessID, intentID, scope)
		if err != nil {
			return err
		}
		o, err := q.GetOrderForLink(ctx, store.GetOrderForLinkParams{BusinessID: businessID, ID: orderID})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrOrderNotFound
		}
		if err != nil {
			return err
		}
		if err := scope.Check(o.OutletID); err != nil {
			return err
		}
		if o.Status != "open" && o.Status != "paid" {
			return api.ErrOrderNotLinkable.WithDetail("Pesanan berstatus %s.", o.Status)
		}
		if o.PaidTotal+r.CapturedAmount.Int64 > o.Total {
			return api.ErrOrderOverpaid.WithDetail("Sisa tagihan Rp%d, pembayaran yatim Rp%d.", max(o.Total-o.PaidTotal, 0), r.CapturedAmount.Int64)
		}
		payID, err := uuid.NewV7()
		if err != nil {
			return err
		}
		resID, err := uuid.NewV7()
		if err != nil {
			return err
		}
		amount := r.CapturedAmount.Int64
		now := s.opt.Now().UTC()
		if err := q.InsertLinkedPayment(ctx, store.InsertLinkedPaymentParams{
			ID: payID, BusinessID: businessID, OutletID: o.OutletID, OrderID: uuid.NullUUID{UUID: o.ID, Valid: true},
			MethodCode: r.MethodCode, ProviderCode: pgtype.Text{String: r.ProviderCode, Valid: true}, Amount: amount,
			Reference: pgtype.Text{String: truncate(r.ProviderRef.String, 100), Valid: r.ProviderRef.Valid},
			IntentID:  uuid.NullUUID{UUID: r.ID, Valid: true}, CreatedBy: by.MembershipID, CreatedAt: now,
		}); err != nil {
			return fmt.Errorf("insert linked payment: %w", err)
		}
		ext, _ := json.Marshal(map[string]any{"orphan_linked": map[string]any{"intent_id": r.ID, "payment_id": payID}})
		if err := q.AddLinkedPaid(ctx, store.AddLinkedPaidParams{Amount: amount, Ext: ext, BusinessID: businessID, ID: o.ID}); err != nil {
			return fmt.Errorf("order paid total: %w", err)
		}
		if n, err := q.SetIntentPayment(ctx, store.SetIntentPaymentParams{PaymentID: uuid.NullUUID{UUID: payID, Valid: true}, BusinessID: businessID, ID: r.ID}); err != nil {
			return err
		} else if n == 0 {
			return api.ErrOrphanResolved
		}
		if err := q.InsertResolution(ctx, store.InsertResolutionParams{
			ID: resID, BusinessID: businessID, IntentID: r.ID, Action: api.ResolutionLinked,
			OrderID: uuid.NullUUID{UUID: o.ID, Valid: true}, PaymentID: uuid.NullUUID{UUID: payID, Valid: true},
			Note: pgtype.Text{String: note, Valid: note != ""}, ResolvedBy: by.MembershipID.UUID,
		}); err != nil {
			return fmt.Errorf("insert resolution: %w", err)
		}
		if err := s.audit(ctx, q, businessID, by, api.AuditOrphanLinked, r.ID, map[string]any{
			"order_id": o.ID, "payment_id": payID, "amount": amount, "reason": orphanReason(r), "note": note,
		}); err != nil {
			return fmt.Errorf("audit: %w", err)
		}
		ev, err := events.New("payment.captured", businessID, map[string]any{
			"payment_id": payID, "order_id": o.ID, "method_code": r.MethodCode, "amount": amount,
			"provider_code": r.ProviderCode, "intent_id": r.ID, "orphan_linked": true,
		})
		if err != nil {
			return err
		}
		ev.OutletID, ev.ActorID = uuid.NullUUID{UUID: o.OutletID, Valid: true}, by.MembershipID
		if err := events.Publish(ctx, tx, ev); err != nil {
			return err
		}
		r.PaymentID = uuid.NullUUID{UUID: payID, Valid: true}
		out = api.Orphan{Intent: toIntent(r), Reason: orphanReason(r), Resolution: &api.Resolution{
			Action: api.ResolutionLinked, OrderID: &o.ID, PaymentID: &payID, Note: note, ResolvedBy: by.MembershipID.UUID, ResolvedAt: now,
		}}
		return nil
	})
	return out, err
}

func (s *IntentService) RefundedOutside(ctx context.Context, businessID, intentID uuid.UUID, note string, scope auth.OutletScope, by api.Actor) (api.Orphan, error) {
	note, err := checkNote(note, true)
	if err != nil {
		return api.Orphan{}, err
	}
	if !by.MembershipID.Valid {
		return api.Orphan{}, apperr.ErrForbidden.WithDetail("Hanya anggota usaha yang bisa menyelesaikan pembayaran yatim.")
	}
	var out api.Orphan
	err = s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		r, err := s.lockOrphan(ctx, q, businessID, intentID, scope)
		if err != nil {
			return err
		}
		resID, err := uuid.NewV7()
		if err != nil {
			return err
		}
		if err := q.InsertResolution(ctx, store.InsertResolutionParams{
			ID: resID, BusinessID: businessID, IntentID: r.ID, Action: api.ResolutionRefundedOutside,
			Note: pgtype.Text{String: note, Valid: true}, ResolvedBy: by.MembershipID.UUID,
		}); err != nil {
			return fmt.Errorf("insert resolution: %w", err)
		}
		if err := s.audit(ctx, q, businessID, by, api.AuditOrphanRefundedOutside, r.ID, map[string]any{
			"amount": r.CapturedAmount.Int64, "reason": orphanReason(r), "note": note,
		}); err != nil {
			return fmt.Errorf("audit: %w", err)
		}
		out = api.Orphan{Intent: toIntent(r), Reason: orphanReason(r), Resolution: &api.Resolution{
			Action: api.ResolutionRefundedOutside, Note: note, ResolvedBy: by.MembershipID.UUID, ResolvedAt: s.opt.Now().UTC(),
		}}
		return nil
	})
	return out, err
}

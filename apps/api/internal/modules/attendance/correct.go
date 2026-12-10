package attendance

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/modules/attendance/api"
	"pos/api/internal/modules/attendance/store"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/tenant"
)

// futureSlack is how far past now a manager may enter a time (a clock a few minutes ahead).
const futureSlack = 5 * time.Minute

func validKind(k string) bool {
	return k == api.KindClockIn || k == api.KindClockOut || k == api.KindBreakStart || k == api.KindBreakEnd
}

// Correct implements api.Service. The row it writes never touches the original: a replacement points at the
// row it replaces, a void removes it from the count, and both stay in the day list with the reason.
func (s *Service) Correct(ctx context.Context, businessID, by uuid.UUID, scope auth.OutletScope, in api.CorrectionInput) (api.Event, error) {
	reason, err := trimReason(in.Reason)
	if err != nil {
		return api.Event{}, err
	}
	if in.ID == uuid.Nil || in.MembershipID == uuid.Nil {
		return api.Event{}, badRequest("id dan membership_id wajib.")
	}
	if !in.Void && !validKind(in.Kind) {
		return api.Event{}, badRequest("Jenis catatan: clock_in, clock_out, break_start, atau break_end.")
	}
	if in.CorrectsID == nil && in.Void {
		return api.Event{}, badRequest("Yang dibatalkan harus menunjuk catatan (corrects_id).")
	}
	outlets, err := scope.Filter(nil)
	if err != nil {
		return api.Event{}, err
	}
	ctx = tenant.WithBusiness(ctx, businessID)
	var out api.Event
	err = s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		if _, _, err := s.begin(ctx, tx); err != nil {
			return err
		}
		q := store.New(tx)
		ok, err := q.MemberVisible(ctx, store.MemberVisibleParams{BusinessID: businessID, ID: in.MembershipID, AllOutlets: outlets == nil, Outlets: nonNil(outlets)})
		if err != nil {
			return err
		}
		if !ok {
			return api.ErrUnknownStaff.WithDetail("Staf %s tidak dikenal.", in.MembershipID)
		}
		kind, at := in.Kind, in.At.UTC()
		var outlet uuid.UUID
		// A resend of the same correction (same id) answers what the first one did, even though the row it
		// corrects is superseded by now.
		if old, err := q.GetEvent(ctx, store.GetEventParams{BusinessID: businessID, ID: in.ID}); err == nil {
			if old.MembershipID != in.MembershipID || old.CorrectsID.UUID != derefID(in.CorrectsID) || old.Voided != in.Void {
				return api.ErrCorrectionIDUsed
			}
			out = api.Event{
				ID: in.ID, OutletID: old.OutletID, Kind: old.Kind, DeviceTime: old.EffectiveAt, ReceivedAt: s.now().UTC(), EffectiveAt: old.EffectiveAt,
				Source: "manager", CorrectsID: in.CorrectsID, Voided: in.Void, Reason: reason,
			}
			return nil
		} else if !isNoRows(err) {
			return err
		}
		if in.CorrectsID != nil {
			t, err := q.GetEvent(ctx, store.GetEventParams{BusinessID: businessID, ID: *in.CorrectsID})
			if isNoRows(err) || (err == nil && t.MembershipID != in.MembershipID) {
				return api.ErrEventNotFound.WithDetail("Catatan %s tidak ada untuk staf ini.", *in.CorrectsID)
			}
			if err != nil {
				return err
			}
			if err := scope.Check(t.OutletID); err != nil {
				return err
			}
			if t.Superseded || t.Voided {
				return api.ErrAlreadyCorrected.WithDetail("Koreksi catatan yang terbaru, bukan yang asli.")
			}
			outlet = t.OutletID
			if in.Void {
				kind, at = t.Kind, t.EffectiveAt
			}
		} else {
			if in.OutletID == nil {
				return badRequest("outlet_id wajib saat menambah catatan yang belum ada.")
			}
			if err := scope.Check(*in.OutletID); err != nil {
				return err
			}
			outlet = *in.OutletID
		}
		if !in.Void && at.After(s.now().Add(futureSlack)) {
			return api.ErrTimeInFuture.WithDetail("Waktu %s belum terjadi.", at.Format(time.RFC3339))
		}
		n, err := q.InsertManagerEvent(ctx, store.InsertManagerEventParams{
			ID: in.ID, BusinessID: businessID, OutletID: outlet, MembershipID: in.MembershipID, Kind: kind, At: at,
			CorrectsID: uuid.NullUUID{UUID: derefID(in.CorrectsID), Valid: in.CorrectsID != nil}, Voided: in.Void,
			Reason: pgtype.Text{String: reason, Valid: true}, CreatedBy: by,
		})
		if err != nil {
			var pe *pgconn.PgError
			if errors.As(err, &pe) && pe.Code == "23505" {
				return api.ErrAlreadyCorrected.WithDetail("Catatan ini sudah dikoreksi orang lain.")
			}
			return err
		}
		if n == 0 { // the same id again: the same request sent twice, or someone else's id
			old, err := q.GetEvent(ctx, store.GetEventParams{BusinessID: businessID, ID: in.ID})
			if err != nil {
				return err
			}
			if old.MembershipID != in.MembershipID || old.CorrectsID.UUID != derefID(in.CorrectsID) || old.Voided != in.Void {
				return api.ErrCorrectionIDUsed
			}
			kind, at = old.Kind, old.EffectiveAt
		}
		out = api.Event{
			ID: in.ID, OutletID: outlet, Kind: kind, DeviceTime: at, ReceivedAt: s.now().UTC(), EffectiveAt: at, Source: "manager",
			CorrectsID: in.CorrectsID, Voided: in.Void, Reason: reason,
		}
		return nil
	})
	return out, err
}

func derefID(id *uuid.UUID) uuid.UUID {
	if id == nil {
		return uuid.Nil
	}
	return *id
}

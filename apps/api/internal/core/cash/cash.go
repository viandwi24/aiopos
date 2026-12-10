// Package cash applies what a cashier does with the drawer: open and close a shift, write the
// closing note, and record cash in and out (docs/specs/cash.md, CORE-25 to CORE-27). Devices push
// these as mutations (shift.open, shift.close, shift.note, cash.movement); core/sync records the
// receipt and calls the handlers here.
//
// What happened at the drawer is a fact, so a handler stores what it can store and flags what is odd
// (needs_review), and rejects only what cannot be stored or is not allowed: a pay-out nobody
// approved, an unknown shift, numbers that do not add up.
//
// The server alone knows the expected cash and the variance. The closing cashier gets them only
// with the right shift.view_expected (blind close, CORE-27 rule 2).
package cash

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/cash/api"
	"pos/api/internal/core/cash/store"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/events"
)

// Limits keep the integer maths far from overflow and one mutation small.
const (
	maxMoney        = 2_000_000_000 // rupiah, for one amount or the counted cash
	maxNoteLen      = 500
	maxDenominators = 50
	maxCount        = 10_000_000 // notes or coins of one denomination
)

// ShiftOpen is the handler to register for api.MutationShiftOpen.
func ShiftOpen() syncapi.Handler { return syncapi.HandlerFunc(openShift) }

// ShiftClose is the handler to register for api.MutationShiftClose.
func ShiftClose() syncapi.Handler { return syncapi.HandlerFunc(closeShift) }

// ShiftNote is the handler to register for api.MutationShiftNote.
func ShiftNote() syncapi.Handler { return syncapi.HandlerFunc(shiftNote) }

// CashMovement is the handler to register for api.MutationCashMovement.
func CashMovement() syncapi.Handler { return syncapi.HandlerFunc(cashMovement) }

func invalid(format string, args ...any) *apperr.Error {
	return apperr.New(apperr.KindUnprocessable, api.RejectInvalidPayload, "Isi mutasi kas tidak valid").WithDetail(format, args...)
}

func reject(code, title, format string, args ...any) *apperr.Error {
	return apperr.New(apperr.KindUnprocessable, code, title).WithDetail(format, args...)
}

func nullUUID(id uuid.UUID) uuid.NullUUID { return uuid.NullUUID{UUID: id, Valid: id != uuid.Nil} }

func text(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }

func tidy(s string) string { return strings.TrimSpace(s) }

// noteOK reports whether a note is short enough.
func noteOK(s string) bool { return utf8.RuneCountInString(s) <= maxNoteLen }

// reviewOrder is the priority of the codes of one answer.
var reviewOrder = []string{
	api.ReviewShiftConflict, api.ReviewActorDisabled, api.ReviewActorOutlet, api.ReviewActorPermission, api.ReviewApproverChanged,
}

// flags collects needs_review reasons.
type flags []string

func (f *flags) add(code string) {
	if !slices.Contains(*f, code) {
		*f = append(*f, code)
	}
}

// verdict is the answer of a handler that applied its mutation: needs_review when anything was flagged.
func (f flags) verdict(answer map[string]any) syncapi.Verdict {
	if len(f) == 0 {
		return syncapi.Verdict{Answer: answer}
	}
	slices.SortStableFunc(f, func(a, b string) int { return slices.Index(reviewOrder, a) - slices.Index(reviewOrder, b) })
	return syncapi.Verdict{NeedsReview: true, Code: f[0], Answer: answer}
}

// actor is the member a mutation says acted. The device token proves the tablet, not the person
// (core/sync/api: Handler), so the member is read and checked here. An unknown person is a
// rejection; a disabled one, one outside the outlet, or one lacking a right is flagged, because
// what happened at the drawer already happened.
func actorOf(ctx context.Context, q *store.Queries, d syncapi.Device, id uuid.UUID, review *flags) (auth.PermissionSet, error) {
	m, err := q.GetMember(ctx, store.GetMemberParams{BusinessID: d.BusinessID, ID: id, OutletID: d.OutletID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, reject(api.RejectUnknownActor, "Pelaku bukan anggota usaha ini", "actor_id %s tidak dikenal di usaha ini.", id)
	}
	if err != nil {
		return nil, err
	}
	if m.Status != "active" {
		review.add(api.ReviewActorDisabled)
	}
	if !m.OutletOk.Valid || !m.OutletOk.Bool {
		review.add(api.ReviewActorOutlet)
	}
	return auth.Effective(auth.Role(m.Role), m.PermissionsAdd, m.PermissionsRemove), nil
}

// shiftOfDevice loads and locks the shift a mutation is about. A shift of another device or of
// another business is "unknown": the answer does not tell which.
func shiftOfDevice(ctx context.Context, q *store.Queries, d syncapi.Device, id uuid.UUID) (store.GetShiftForUpdateRow, error) {
	s, err := q.GetShiftForUpdate(ctx, store.GetShiftForUpdateParams{BusinessID: d.BusinessID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && s.DeviceID != d.ID) {
		return store.GetShiftForUpdateRow{}, reject(api.RejectUnknownShift, "Shift tidak dikenal", "Shift %s tidak ada untuk perangkat ini.", id)
	}
	return s, err
}

func publish(ctx context.Context, tx pgx.Tx, d syncapi.Device, m syncapi.Mutation, typ string, payload map[string]any, at time.Time) error {
	ev, err := events.New(typ, d.BusinessID, payload)
	if err != nil {
		return err
	}
	ev.OutletID, ev.DeviceID, ev.ActorID = nullUUID(d.OutletID), nullUUID(d.ID), nullUUID(m.ActorID)
	if !at.IsZero() && !at.After(time.Now()) {
		ev.OccurredAt = at.UTC()
	}
	return events.Publish(ctx, tx, ev)
}

// at is the time a device gave for what it did, or the mutation's own time when it gave none.
func at(claimed, fallback time.Time) time.Time {
	if claimed.IsZero() {
		return fallback
	}
	return claimed
}

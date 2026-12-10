package cash

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/cash/api"
	"pos/api/internal/core/cash/store"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
)

// openIn is the shift.open payload as the cashier app sends it: the shift row, in column names.
// Who opened it is the mutation's actor_id, and the drawer is the one of the pushing device.
type openIn struct {
	Shift struct {
		ID          uuid.UUID `json:"id"`
		BusinessID  uuid.UUID `json:"business_id"`
		OutletID    uuid.UUID `json:"outlet_id"`
		DeviceID    uuid.UUID `json:"device_id"`
		OpenedAt    time.Time `json:"opened_at"`
		OpeningCash *int64    `json:"opening_cash"`
	} `json:"shift"`
}

func openShift(ctx context.Context, tx pgx.Tx, d syncapi.Device, m syncapi.Mutation) (syncapi.Verdict, error) {
	var in openIn
	if err := json.Unmarshal(m.Payload, &in); err != nil {
		return syncapi.Verdict{}, invalid("Payload bukan JSON shift.open yang benar.")
	}
	s := &in.Shift
	if s.ID == uuid.Nil {
		return syncapi.Verdict{}, invalid("shift.id wajib.")
	}
	if (s.BusinessID != uuid.Nil && s.BusinessID != d.BusinessID) || (s.OutletID != uuid.Nil && s.OutletID != d.OutletID) ||
		(s.DeviceID != uuid.Nil && s.DeviceID != d.ID) {
		return syncapi.Verdict{}, reject(api.RejectWrongScope, "Shift bukan milik perangkat ini",
			"Usaha, outlet, atau perangkat di payload berbeda dari perangkat yang mengirim.")
	}
	if s.OpeningCash == nil || *s.OpeningCash < 0 || *s.OpeningCash > maxMoney {
		return syncapi.Verdict{}, invalid("shift.opening_cash wajib: bilangan bulat rupiah 0 sampai %d.", maxMoney)
	}

	q := store.New(tx)
	var review flags
	perms, err := actorOf(ctx, q, d, m.ActorID, &review)
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if !perms.Has(auth.ShiftOpenClose) {
		review.add(api.ReviewActorPermission)
	}

	// Exactly once: the same shift arriving again (an outbox rebuilt after a reinstall) is done.
	if cur, err := q.GetShiftForUpdate(ctx, store.GetShiftForUpdateParams{BusinessID: d.BusinessID, ID: s.ID}); err == nil {
		if cur.DeviceID != d.ID {
			return syncapi.Verdict{}, reject(api.RejectShiftIDTaken, "ID shift sudah dipakai", "Shift %s milik perangkat lain.", s.ID)
		}
		return syncapi.Verdict{}, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return syncapi.Verdict{}, err
	}

	drawer, err := q.GetDrawerOfDevice(ctx, store.GetDrawerOfDeviceParams{BusinessID: d.BusinessID, DeviceID: nullUUID(d.ID)})
	if errors.Is(err, pgx.ErrNoRows) {
		return syncapi.Verdict{}, reject(api.RejectNoDrawer, "Perangkat belum punya laci kas", "Perangkat %s tidak terikat ke laci kas.", d.ID)
	}
	if err != nil {
		return syncapi.Verdict{}, err
	}

	// One open shift per drawer (CORE-25 rule 2). A second one opened offline is kept and marked,
	// never dropped: its sales are already linked to it and the cash is real.
	status, code := "open", pgtype.Text{}
	if _, err := q.GetOpenShiftOfDrawer(ctx, store.GetOpenShiftOfDrawerParams{BusinessID: d.BusinessID, CashDrawerID: drawer}); err == nil {
		status, code = "conflict", text(api.ReviewShiftConflict)
		review.add(api.ReviewShiftConflict)
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return syncapi.Verdict{}, err
	}

	openedAt := at(s.OpenedAt, m.CreatedAt)
	n, err := q.InsertShift(ctx, store.InsertShiftParams{
		ID: s.ID, BusinessID: d.BusinessID, OutletID: d.OutletID, CashDrawerID: drawer, DeviceID: d.ID,
		Status: status, ReviewCode: code, OpenedBy: m.ActorID, OpenedAt: openedAt, OpeningCash: *s.OpeningCash,
	})
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if n == 0 {
		// Another transaction opened a shift on this drawer between the check and the insert: try
		// again, the next attempt sees it and stores this one as a conflict. Otherwise the id is
		// taken by a shift of another business, which this business cannot see.
		if status == "open" {
			if _, err := q.GetOpenShiftOfDrawer(ctx, store.GetOpenShiftOfDrawerParams{BusinessID: d.BusinessID, CashDrawerID: drawer}); err == nil {
				return syncapi.Verdict{}, errors.New("drawer opened concurrently")
			}
		}
		return syncapi.Verdict{}, reject(api.RejectShiftIDTaken, "ID shift sudah dipakai", "Shift %s sudah ada.", s.ID)
	}
	if err := publish(ctx, tx, d, m, "shift.opened", map[string]any{
		"shift_id": s.ID, "cash_drawer_id": drawer, "opening_cash": *s.OpeningCash, "status": status,
	}, openedAt); err != nil {
		return syncapi.Verdict{}, err
	}
	return review.verdict(nil), nil
}

// closeIn is the shift.close payload. There is no expected cash and no variance in it: the server
// computes them, and the cashier must not be able to steer them. The closer is the actor.
type closeIn struct {
	ShiftID       uuid.UUID        `json:"shift_id"`
	ClosedAt      time.Time        `json:"closed_at"`
	CountedCash   *int64           `json:"counted_cash"`
	Denominations map[string]int64 `json:"denominations"`
	CloseNote     string           `json:"close_note"`
}

// counted checks what the cashier counted: a total, or notes and coins per denomination, or both
// (then they must agree). The detail is information; the total is what the variance is built on.
func (c *closeIn) counted() (total int64, detail []byte, err error) {
	var sum int64
	if len(c.Denominations) > maxDenominators {
		return 0, nil, invalid("denominations terlalu banyak.")
	}
	for k, n := range c.Denominations {
		face, perr := strconv.ParseInt(k, 10, 64)
		if perr != nil || face <= 0 || face > maxMoney || n < 0 || n > maxCount {
			return 0, nil, invalid("denominations harus berisi pecahan rupiah (angka > 0) dan jumlah lembar >= 0.")
		}
		sum += face * n // at most maxMoney * maxCount, and maxDenominators of them: far below 2^63
	}
	switch {
	case c.CountedCash == nil && len(c.Denominations) == 0:
		return 0, nil, invalid("counted_cash atau denominations wajib.")
	case c.CountedCash == nil:
		total = sum
	default:
		total = *c.CountedCash
		if len(c.Denominations) > 0 && sum != total {
			return 0, nil, reject(api.RejectValidationFailed, "Hitungan pecahan tidak sama dengan total",
				"Jumlah pecahan Rp%d berbeda dari counted_cash Rp%d.", sum, total)
		}
	}
	if total < 0 || total > maxMoney {
		return 0, nil, invalid("counted_cash harus bilangan bulat rupiah 0 sampai %d.", maxMoney)
	}
	if len(c.Denominations) > 0 {
		detail, _ = json.Marshal(c.Denominations)
	}
	return total, detail, nil
}

// expected is "kas seharusnya" (CORE-25 rule 5) and the parts it is made of.
func expected(t store.ShiftCashTotalsRow) int64 {
	return t.OpeningCash + t.CashSales + t.ReceivableCash + t.PayIn - t.PayOut - t.RefundsCash
}

func breakdown(t store.ShiftCashTotalsRow) map[string]int64 {
	return map[string]int64{
		"opening_cash": t.OpeningCash, "cash_sales": t.CashSales, "receivable_cash": t.ReceivableCash,
		"pay_in": t.PayIn, "pay_out": t.PayOut, "refunds_cash": t.RefundsCash,
	}
}

// settings of the business for closing; a business without a settings row gets the defaults.
func settings(ctx context.Context, q *store.Queries, biz uuid.UUID) (threshold int64, blind bool, err error) {
	s, err := q.GetCashSettings(ctx, biz)
	if errors.Is(err, pgx.ErrNoRows) {
		return api.DefaultVarianceThreshold, true, nil
	}
	return s.CashVarianceNoteThreshold, s.BlindClose, err
}

// closeAnswer is what the closing person may read. note_required is for everyone: the cashier must
// be asked for a note. The numbers only with shift.view_expected, or when the business turned the
// blind close off. A cashier never learns the expected cash, the variance, or its direction.
func closeAnswer(perms auth.PermissionSet, blind bool, noteRequired bool, t store.ShiftCashTotalsRow, exp, variance int64) map[string]any {
	out := map[string]any{}
	if noteRequired {
		out["note_required"] = true
	}
	if perms.Has(auth.ShiftViewExpected) || !blind {
		out["expected_cash"], out["variance"], out["breakdown"] = exp, variance, breakdown(t)
	}
	return out
}

func closeShift(ctx context.Context, tx pgx.Tx, d syncapi.Device, m syncapi.Mutation) (syncapi.Verdict, error) {
	var in closeIn
	if err := json.Unmarshal(m.Payload, &in); err != nil {
		return syncapi.Verdict{}, invalid("Payload bukan JSON shift.close yang benar.")
	}
	if in.ShiftID == uuid.Nil {
		return syncapi.Verdict{}, invalid("shift_id wajib.")
	}
	counted, detail, err := in.counted()
	if err != nil {
		return syncapi.Verdict{}, err
	}
	note := tidy(in.CloseNote)
	if !noteOK(note) {
		return syncapi.Verdict{}, invalid("close_note paling panjang %d karakter.", maxNoteLen)
	}

	q := store.New(tx)
	var review flags
	perms, err := actorOf(ctx, q, d, m.ActorID, &review)
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if !perms.Has(auth.ShiftOpenClose) {
		review.add(api.ReviewActorPermission)
	}
	s, err := shiftOfDevice(ctx, q, d, in.ShiftID)
	if err != nil {
		return syncapi.Verdict{}, err
	}
	threshold, blind, err := settings(ctx, q, d.BusinessID)
	if err != nil {
		return syncapi.Verdict{}, err
	}
	totals, err := q.ShiftCashTotals(ctx, store.ShiftCashTotalsParams{BusinessID: d.BusinessID, ID: s.ID})
	if err != nil {
		return syncapi.Verdict{}, err
	}

	if s.Status == "closed" {
		// Closed already (the same count sent in a new mutation, or closed by an admin): nothing to
		// write; the closer still gets the answer for their role, from the stored numbers.
		if s.ExpectedCash.Valid && s.Variance.Valid {
			return syncapi.Verdict{Answer: closeAnswer(perms, blind, s.NoteRequired, totals, s.ExpectedCash.Int64, s.Variance.Int64)}, nil
		}
		return syncapi.Verdict{}, nil
	}

	exp := expected(totals)
	variance := counted - exp
	noteRequired := note == "" && abs(variance) > threshold
	closedAt := at(in.ClosedAt, m.CreatedAt)
	if closedAt.Before(s.OpenedAt) {
		closedAt = s.OpenedAt
	}
	if err := q.CloseShift(ctx, store.CloseShiftParams{
		BusinessID: d.BusinessID, ID: s.ID, ClosedBy: nullUUID(m.ActorID), ClosedAt: &closedAt,
		CountedCash: pgtype.Int8{Int64: counted, Valid: true}, CountedDetail: detail,
		ExpectedCash: pgtype.Int8{Int64: exp, Valid: true}, Variance: pgtype.Int8{Int64: variance, Valid: true},
		CloseNote: text(note), NoteRequired: noteRequired,
	}); err != nil {
		return syncapi.Verdict{}, err
	}
	if err := publish(ctx, tx, d, m, "shift.closed", map[string]any{
		"shift_id": s.ID, "counted_cash": counted, "expected_cash": exp, "variance": variance, "note_required": noteRequired,
	}, closedAt); err != nil {
		return syncapi.Verdict{}, err
	}
	return review.verdict(closeAnswer(perms, blind, noteRequired, totals, exp, variance)), nil
}

func abs(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// noteIn is the shift.note payload: the note of a shift that closed with a large variance and none.
type noteIn struct {
	ShiftID   uuid.UUID `json:"shift_id"`
	CloseNote string    `json:"close_note"`
}

func shiftNote(ctx context.Context, tx pgx.Tx, d syncapi.Device, m syncapi.Mutation) (syncapi.Verdict, error) {
	var in noteIn
	if err := json.Unmarshal(m.Payload, &in); err != nil {
		return syncapi.Verdict{}, invalid("Payload bukan JSON shift.note yang benar.")
	}
	note := tidy(in.CloseNote)
	if in.ShiftID == uuid.Nil || note == "" || !noteOK(note) {
		return syncapi.Verdict{}, invalid("shift_id dan close_note wajib; catatan paling panjang %d karakter.", maxNoteLen)
	}
	q := store.New(tx)
	var review flags
	if _, err := actorOf(ctx, q, d, m.ActorID, &review); err != nil {
		return syncapi.Verdict{}, err
	}
	s, err := shiftOfDevice(ctx, q, d, in.ShiftID)
	if err != nil {
		return syncapi.Verdict{}, err
	}
	switch {
	case s.Status != "closed" || s.ClosedBy.UUID != m.ActorID:
		return syncapi.Verdict{}, apperr.New(apperr.KindUnprocessable, api.RejectNotCloser, "Hanya penutup shift yang boleh menulis catatan").
			WithDetail("Shift %s belum ditutup, atau ditutup oleh orang lain.", s.ID)
	case !s.NoteRequired:
		return syncapi.Verdict{}, apperr.New(apperr.KindUnprocessable, api.RejectNoteNotRequired, "Shift ini tidak membutuhkan catatan").
			WithDetail("Shift %s tidak menunggu catatan.", s.ID)
	}
	if err := q.SetShiftNote(ctx, store.SetShiftNoteParams{BusinessID: d.BusinessID, ID: s.ID, CloseNote: text(note)}); err != nil {
		return syncapi.Verdict{}, err
	}
	return review.verdict(nil), nil
}

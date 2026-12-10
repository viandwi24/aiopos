package payments

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/payments/api"
	"pos/api/internal/core/payments/store"
)

// AuditMdrAdded is the audit action of a new MDR row.
const AuditMdrAdded = "payment_mdr.added"

var _ api.Mdr = (*Service)(nil)

func mdrInvalid(field, format string, args ...any) error {
	msg := fmt.Sprintf(format, args...)
	return api.ErrMdrInvalid.WithDetail("%s", msg).WithField(field, "invalid", msg)
}

func mdrOf(id uuid.UUID, code, name string, pct int32, fixed int64, from pgtype.Date, note string, at time.Time) api.MdrRate {
	return api.MdrRate{ID: id, MethodCode: code, MethodName: name, PctBP: pct, FixedAmount: fixed, EffectiveFrom: from.Time.Format("2006-01-02"), Note: note, CreatedAt: at}
}

// ListMdr implements api.Mdr: every row ever typed, newest first per method.
func (s *Service) ListMdr(ctx context.Context, businessID uuid.UUID) ([]api.MdrRate, error) {
	var out []api.MdrRate
	err := s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := store.New(tx).ListMdrRates(ctx, businessID)
		if err != nil {
			return fmt.Errorf("list mdr: %w", err)
		}
		out = make([]api.MdrRate, 0, len(rows))
		for _, r := range rows {
			out = append(out, mdrOf(r.ID, r.MethodCode, r.MethodName, r.PctBp, r.FixedAmount, r.EffectiveFrom, r.Note, r.CreatedAt))
		}
		return nil
	})
	return out, err
}

// AddMdr implements api.Mdr. The method must be one of the business that can carry a fee (not cash or a
// receivable). Percent 0 with fixed 0 is allowed: "no MDR from this date".
func (s *Service) AddMdr(ctx context.Context, businessID uuid.UUID, in api.MdrInput, by api.Actor) (api.MdrRate, error) {
	if in.PctBP < 0 || in.PctBP > api.MaxMdrPctBP {
		return api.MdrRate{}, mdrInvalid("pct_bp", "Persen MDR harus 0 sampai 100.")
	}
	if in.FixedAmount < 0 || in.FixedAmount > api.MaxMdrFixed {
		return api.MdrRate{}, mdrInvalid("fixed_amount", "Biaya tetap harus 0 sampai Rp1 miliar.")
	}
	t, err := time.Parse("2006-01-02", in.EffectiveFrom)
	if err != nil {
		return api.MdrRate{}, mdrInvalid("effective_from", "Tanggal berlaku bukan YYYY-MM-DD.")
	}
	if utf8.RuneCountInString(in.Note) > api.MaxMdrNoteRunes {
		return api.MdrRate{}, mdrInvalid("note", "Catatan paling banyak %d karakter.", api.MaxMdrNoteRunes)
	}
	id := in.ID
	if id == uuid.Nil {
		if id, err = uuid.NewV7(); err != nil {
			return api.MdrRate{}, err
		}
	}
	var out api.MdrRate
	err = s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		if cur, err := q.GetMdrRate(ctx, store.GetMdrRateParams{BusinessID: businessID, ID: id}); err == nil {
			out = mdrOf(cur.ID, cur.MethodCode, cur.MethodName, cur.PctBp, cur.FixedAmount, cur.EffectiveFrom, cur.Note, cur.CreatedAt)
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		kind, err := q.MethodKindOf(ctx, store.MethodKindOfParams{BusinessID: businessID, Code: in.MethodCode})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrMethodNotFound
		}
		if err != nil {
			return err
		}
		if kind == api.KindCash || kind == api.KindReceivable {
			return mdrInvalid("method_code", "Tunai dan kasbon tidak dikenai MDR.")
		}
		from := pgtype.Date{Time: t, Valid: true}
		if err := q.InsertMdrRate(ctx, store.InsertMdrRateParams{
			ID: id, BusinessID: businessID, MethodCode: in.MethodCode, PctBp: in.PctBP, FixedAmount: in.FixedAmount,
			EffectiveFrom: from, Note: in.Note, CreatedBy: by.MembershipID,
		}); err != nil {
			return fmt.Errorf("insert mdr: %w", err)
		}
		raw, err := json.Marshal(map[string]any{"method_code": in.MethodCode, "pct_bp": in.PctBP, "fixed_amount": in.FixedAmount, "effective_from": in.EffectiveFrom})
		if err != nil {
			return err
		}
		if err := q.InsertAuditLog(ctx, store.InsertAuditLogParams{
			BusinessID: businessID, ActorMembershipID: by.MembershipID, ActorUserID: by.UserID, Action: AuditMdrAdded,
			TargetType: pgtype.Text{String: "payment_mdr", Valid: true}, TargetID: uuid.NullUUID{UUID: id, Valid: true}, Data: raw,
		}); err != nil {
			return err
		}
		cur, err := q.GetMdrRate(ctx, store.GetMdrRateParams{BusinessID: businessID, ID: id})
		if err != nil {
			return err
		}
		out = mdrOf(cur.ID, cur.MethodCode, cur.MethodName, cur.PctBp, cur.FixedAmount, cur.EffectiveFrom, cur.Note, cur.CreatedAt)
		return nil
	})
	return out, err
}

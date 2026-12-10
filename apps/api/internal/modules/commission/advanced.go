package commission

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/modules/commission/api"
	"pos/api/internal/modules/commission/store"
)

var _ api.Advanced = (*Service)(nil)

// parseMonth reads YYYY-MM and returns the first and last day of that calendar month.
func parseMonth(field, v string) (first, last time.Time, err error) {
	t, perr := time.Parse("2006-01", v)
	if perr != nil {
		return first, last, invalid(field, "Bulan %q bukan YYYY-MM.", v)
	}
	return t, t.AddDate(0, 1, -1), nil
}

// BonusOf is the target bonus of a month: the highest tier whose MinBase the net base reaches, applied as
// BonusRateBP of the whole base, rounded half up to a whole rupiah like the commission itself. No tier reached
// (or a base of zero or less) earns nothing. Returns the tier reached, if any.
func BonusOf(netBase int64, tiers []api.Tier) (bonus int64, reached *api.Tier) {
	if netBase <= 0 {
		return 0, nil
	}
	for i := range tiers {
		if netBase >= tiers[i].MinBase && (reached == nil || tiers[i].MinBase > reached.MinBase) {
			reached = &tiers[i]
		}
	}
	if reached == nil {
		return 0, nil
	}
	return Commission(netBase, reached.BonusRateBP), reached
}

// PutTiers implements api.Advanced. The tiers of a group are configuration and are replaced as a whole.
func (s *Service) PutTiers(ctx context.Context, businessID uuid.UUID, by api.Actor, groupID uuid.UUID, tiers []api.Tier) ([]api.Tier, error) {
	if len(tiers) > api.MaxTiers {
		return nil, invalid("tiers", "Paling banyak %d tingkat.", api.MaxTiers)
	}
	seen := map[int64]bool{}
	for _, t := range tiers {
		if t.MinBase < 1 || t.MinBase > api.MaxTierBase {
			return nil, invalid("tiers", "Target penjualan bersih harus lebih dari 0.")
		}
		if t.BonusRateBP < 1 || t.BonusRateBP > api.BP {
			return nil, invalid("tiers", "Persen bonus harus lebih dari 0 sampai 100.")
		}
		if seen[t.MinBase] {
			return nil, invalid("tiers", "Dua tingkat tidak boleh punya target yang sama.")
		}
		seen[t.MinBase] = true
	}
	out := append([]api.Tier(nil), tiers...)
	sort.Slice(out, func(i, j int) bool { return out[i].MinBase < out[j].MinBase })
	err := s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		if _, err := q.GetGroup(ctx, store.GetGroupParams{BusinessID: businessID, ID: groupID}); errors.Is(err, pgx.ErrNoRows) {
			return api.ErrNotFound.WithDetail("Grup komisi tidak ditemukan.")
		} else if err != nil {
			return err
		}
		// A new version starts this month (business time zone); past months keep the version they had.
		today, err := q.BusinessLocalDate(ctx, store.BusinessLocalDateParams{Instant: time.Now().UTC(), BusinessID: businessID})
		if err != nil {
			return fmt.Errorf("local date: %w", err)
		}
		from := time.Date(today.Time.Year(), today.Time.Month(), 1, 0, 0, 0, 0, time.UTC)
		eff := pgtype.Date{Time: from, Valid: true}
		if err := q.DeleteTiersOfVersion(ctx, store.DeleteTiersOfVersionParams{BusinessID: businessID, GroupID: groupID, EffectiveFrom: eff}); err != nil {
			return fmt.Errorf("clear tiers: %w", err)
		}
		setID, err := uuid.NewV7()
		if err != nil {
			return err
		}
		if err := q.UpsertTierSet(ctx, store.UpsertTierSetParams{ID: setID, BusinessID: businessID, GroupID: groupID, EffectiveFrom: eff}); err != nil {
			return fmt.Errorf("tier set: %w", err)
		}
		for _, t := range out {
			id, err := uuid.NewV7()
			if err != nil {
				return err
			}
			if err := q.InsertTier(ctx, store.InsertTierParams{ID: id, BusinessID: businessID, GroupID: groupID, MinBase: t.MinBase, BonusRateBp: t.BonusRateBP, EffectiveFrom: eff}); err != nil {
				return fmt.Errorf("insert tier: %w", err)
			}
		}
		return s.audit(ctx, q, businessID, by, "commission.tiers_set", groupID, map[string]any{"count": len(out), "tiers": out})
	})
	return out, err
}

// Payable implements api.Advanced. For one calendar month (business time zone) it joins three things per staff
// member: the ledger (net base and commission of the month, refunds on their own day), the bonus of the tiers of
// the group the member belongs to on the last day of the month (or today, while the month runs), using the tier
// version valid for that month (a later edit never changes a past month), and the payouts
// recorded for that month. Nothing is stored: the same month read twice gives the same numbers.
func (s *Service) Payable(ctx context.Context, businessID uuid.UUID, month string) (api.PayableReport, error) {
	first, last, err := parseMonth("month", month)
	if err != nil {
		return api.PayableReport{}, err
	}
	out := api.PayableReport{Month: month}
	err = s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		tz, err := q.Timezone(ctx, businessID)
		if err != nil {
			return fmt.Errorf("timezone: %w", err)
		}
		out.Timezone = tz
		today, err := q.BusinessLocalDate(ctx, store.BusinessLocalDateParams{Instant: time.Now().UTC(), BusinessID: businessID})
		if err != nil {
			return fmt.Errorf("local date: %w", err)
		}
		asOf := last
		if today.Valid && today.Time.Before(asOf) {
			asOf = today.Time
		}
		ledger, err := q.MonthByStaff(ctx, store.MonthByStaffParams{
			BusinessID: businessID, FirstDay: pgtype.Date{Time: first, Valid: true}, LastDay: pgtype.Date{Time: last, Valid: true},
		})
		if err != nil {
			return fmt.Errorf("month: %w", err)
		}
		paid, err := q.PaidByStaff(ctx, store.PaidByStaffParams{BusinessID: businessID, Period: pgtype.Date{Time: first, Valid: true}})
		if err != nil {
			return fmt.Errorf("paid: %w", err)
		}
		rows := map[uuid.UUID]*api.PayableRow{}
		get := func(id uuid.UUID, name, role string) *api.PayableRow {
			r, ok := rows[id]
			if !ok {
				r = &api.PayableRow{MembershipID: id, StaffName: name, StaffRole: role}
				rows[id] = r
			}
			return r
		}
		for _, l := range ledger {
			r := get(l.MembershipID, l.DisplayName, l.Role)
			r.NetBase, r.Commission = l.Base, l.Commission
		}
		for _, p := range paid {
			get(p.MembershipID, p.DisplayName, p.Role).Paid = p.Paid
		}
		tierCache := map[uuid.UUID][]api.Tier{}
		for _, r := range rows {
			g, err := q.ActiveMembership(ctx, store.ActiveMembershipParams{
				BusinessID: businessID, MembershipID: r.MembershipID, OnDate: pgtype.Date{Time: asOf, Valid: true},
			})
			if err == nil {
				gid := g.GroupID
				r.GroupID = &gid
				if name, err := q.GroupNameOf(ctx, store.GroupNameOfParams{BusinessID: businessID, ID: gid}); err == nil {
					r.GroupName = name
				}
				tiers, ok := tierCache[gid]
				if !ok {
					rs, err := q.ListTiers(ctx, store.ListTiersParams{BusinessID: businessID, GroupID: gid, MonthFirst: pgtype.Date{Time: first, Valid: true}})
					if err != nil {
						return fmt.Errorf("tiers: %w", err)
					}
					for _, t := range rs {
						tiers = append(tiers, api.Tier{MinBase: t.MinBase, BonusRateBP: t.BonusRateBp})
					}
					tierCache[gid] = tiers
				}
				bonus, reached := BonusOf(r.NetBase, tiers)
				r.Bonus = bonus
				if reached != nil {
					m := reached.MinBase
					r.TierMinBase, r.BonusRateBP = &m, reached.BonusRateBP
				}
				for i := range tiers {
					if tiers[i].MinBase > r.NetBase && (r.NextTier == nil || tiers[i].MinBase < r.NextTier.MinBase) {
						t := tiers[i]
						r.NextTier = &t
					}
				}
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("group of %s: %w", r.MembershipID, err)
			}
			r.Due = r.Commission + r.Bonus
			r.Outstanding = r.Due - r.Paid
			r.Status = payStatus(r.Due, r.Paid)
		}
		out.Rows = make([]api.PayableRow, 0, len(rows))
		for _, r := range rows {
			out.Rows = append(out.Rows, *r)
			out.Due += r.Due
			out.Paid += r.Paid
			out.Outstand += r.Outstanding
		}
		sort.Slice(out.Rows, func(i, j int) bool {
			if out.Rows[i].StaffName != out.Rows[j].StaffName {
				return out.Rows[i].StaffName < out.Rows[j].StaffName
			}
			return out.Rows[i].MembershipID.String() < out.Rows[j].MembershipID.String()
		})
		return nil
	})
	return out, err
}

func payStatus(due, paid int64) string {
	switch {
	case due <= 0 && paid == 0:
		return api.PayNone
	case paid == 0:
		return api.PayUnpaid
	case paid < due:
		return api.PayPartial
	case paid == due:
		return api.PayPaid
	}
	return api.PayOver
}

func payoutOf(id, membership uuid.UUID, name string, period pgtype.Date, amount int64, paidOn pgtype.Date, note string, reverses uuid.NullUUID, at time.Time) api.Payout {
	p := api.Payout{ID: id, MembershipID: membership, StaffName: name, Amount: amount, Note: note, CreatedAt: at, PaidOn: dayText(paidOn)}
	if period.Valid {
		p.Month = period.Time.Format("2006-01")
	}
	if reverses.Valid {
		r := reverses.UUID
		p.ReversesID = &r
	}
	return p
}

// ListPayouts implements api.Advanced. month "" lists the latest payouts of every month.
func (s *Service) ListPayouts(ctx context.Context, businessID uuid.UUID, month string, membershipID *uuid.UUID) ([]api.Payout, error) {
	var period pgtype.Date
	if month != "" {
		first, _, err := parseMonth("month", month)
		if err != nil {
			return nil, err
		}
		period = pgtype.Date{Time: first, Valid: true}
	}
	var member uuid.NullUUID
	if membershipID != nil {
		member = uuid.NullUUID{UUID: *membershipID, Valid: true}
	}
	var out []api.Payout
	err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		rows, err := q.ListPayouts(ctx, store.ListPayoutsParams{BusinessID: businessID, Period: period, MembershipID: member})
		if err != nil {
			return fmt.Errorf("list payouts: %w", err)
		}
		out = make([]api.Payout, 0, len(rows))
		for _, r := range rows {
			out = append(out, payoutOf(r.ID, r.MembershipID, r.DisplayName, r.Period, r.Amount, r.PaidOn, r.Note, r.ReversesID, r.CreatedAt))
		}
		return nil
	})
	return out, err
}

// RecordPayout implements api.Advanced. Payouts are never changed or deleted: a positive amount records money
// paid out for a month; a negative amount, with the payout it reverses, takes some or all of it back (a
// mistaken amount is corrected by taking it back and recording the right one). A resent id returns the payout
// already made. A take-back cannot exceed what is left of the payout it reverses.
func (s *Service) RecordPayout(ctx context.Context, businessID uuid.UUID, by api.Actor, in api.PayoutInput) (api.Payout, error) {
	first, _, err := parseMonth("month", in.Month)
	if err != nil {
		return api.Payout{}, err
	}
	paidOn, err := parseDay("paid_on", in.PaidOn)
	if err != nil {
		return api.Payout{}, err
	}
	if in.Amount == 0 || in.Amount > api.MaxPayoutAmount || in.Amount < -api.MaxPayoutAmount {
		return api.Payout{}, invalid("amount", "Jumlah harus bukan nol dan paling banyak Rp100 miliar.")
	}
	if (in.Amount < 0) != (in.ReversesID != nil) {
		return api.Payout{}, invalid("reverses_id", "Koreksi bernilai negatif harus menyebut pembayaran yang dikoreksi, dan pembayaran biasa tidak boleh menyebutnya.")
	}
	note := in.Note
	if len([]rune(note)) > api.MaxNoteLen {
		return api.Payout{}, invalid("note", "Catatan paling banyak %d karakter.", api.MaxNoteLen)
	}
	id := in.ID
	if id == uuid.Nil {
		if id, err = uuid.NewV7(); err != nil {
			return api.Payout{}, err
		}
	}
	var out api.Payout
	err = s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		if cur, err := q.GetPayout(ctx, store.GetPayoutParams{BusinessID: businessID, ID: id}); err == nil {
			rows, lerr := q.ListPayouts(ctx, store.ListPayoutsParams{BusinessID: businessID, Period: cur.Period, MembershipID: uuid.NullUUID{UUID: cur.MembershipID, Valid: true}})
			if lerr != nil {
				return lerr
			}
			for _, r := range rows {
				if r.ID == id {
					out = payoutOf(r.ID, r.MembershipID, r.DisplayName, r.Period, r.Amount, r.PaidOn, r.Note, r.ReversesID, r.CreatedAt)
				}
			}
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		ok, err := q.MembershipExists(ctx, store.MembershipExistsParams{BusinessID: businessID, ID: in.MembershipID})
		if err != nil {
			return err
		}
		if !ok {
			return invalid("membership_id", "Staf tidak ditemukan.")
		}
		var reverses uuid.NullUUID
		if in.ReversesID != nil {
			orig, err := q.GetPayout(ctx, store.GetPayoutParams{BusinessID: businessID, ID: *in.ReversesID})
			if errors.Is(err, pgx.ErrNoRows) || (err == nil && (orig.MembershipID != in.MembershipID || orig.Amount <= 0 || !orig.Period.Time.Equal(first))) {
				return api.ErrPayoutNotFound.WithDetail("Pembayaran yang dikoreksi tidak ada untuk staf dan bulan itu.")
			}
			if err != nil {
				return err
			}
			if _, err := q.LockPayout(ctx, store.LockPayoutParams{BusinessID: businessID, ID: *in.ReversesID}); err != nil {
				return err
			}
			back, err := q.ReversedOfPayout(ctx, store.ReversedOfPayoutParams{BusinessID: businessID, ID: uuid.NullUUID{UUID: *in.ReversesID, Valid: true}})
			if err != nil {
				return err
			}
			if back-in.Amount > orig.Amount { // in.Amount is negative
				return invalid("amount", "Koreksi melebihi sisa pembayaran itu (sisa Rp%d).", orig.Amount-back)
			}
			reverses = uuid.NullUUID{UUID: *in.ReversesID, Valid: true}
		}
		if err := q.InsertPayout(ctx, store.InsertPayoutParams{
			ID: id, BusinessID: businessID, MembershipID: in.MembershipID, Period: pgtype.Date{Time: first, Valid: true}, Amount: in.Amount,
			PaidOn: paidOn, Note: note, ReversesID: reverses, CreatedBy: by.MembershipID,
		}); err != nil {
			return fmt.Errorf("insert payout: %w", err)
		}
		if err := s.audit(ctx, q, businessID, by, "commission.payout_recorded", id, map[string]any{
			"membership_id": in.MembershipID, "month": in.Month, "amount": in.Amount, "reverses_id": in.ReversesID,
		}); err != nil {
			return err
		}
		name, err := q.MembershipName(ctx, store.MembershipNameParams{BusinessID: businessID, ID: in.MembershipID})
		if err != nil {
			return err
		}
		out = payoutOf(id, in.MembershipID, name, pgtype.Date{Time: first, Valid: true}, in.Amount, paidOn, note, reverses, time.Now().UTC())
		return nil
	})
	return out, err
}

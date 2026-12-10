package sync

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

	"pos/api/internal/core/sync/api"
	"pos/api/internal/platform/apperr"
)

var _ api.Reviews = (*Service)(nil)

// ErrHeldNeedsDecision answers an acknowledgement of a held mutation that is still waiting: it is
// accepted or rejected through the device's held-mutations/resolve, not marked handled.
var ErrHeldNeedsDecision = apperr.New(apperr.KindConflict, "held_needs_decision", "Data ini masih ditahan").
	WithDetail("Data dari perangkat yang dicabut diterima atau ditolak lewat layar Perangkat, bukan ditandai selesai.")

// reviewSelect reads one review row. The status rule (docs/specs/sync.md "Perlu ditinjau"):
// resolved when acknowledged, or when the owner rejected the held mutation; open otherwise.
const reviewSelect = `
	select r.mutation_id, r.type, r.result, coalesce(r.error_code, ''), r.from_revoked_device and coalesce(h.status, '') = 'held',
	       r.device_id, coalesce(d.code, ''), coalesce(d.name, ''), coalesce(d.outlet_id, '00000000-0000-0000-0000-000000000000'::uuid),
	       r.device_seq, r.received_at, r.summary,
	       coalesce((select m.display_name from memberships m
	                 where m.business_id = r.business_id and m.id = coalesce((r.summary->>'actor_id')::uuid, h.actor_id)), ''),
	       case when rr.mutation_id is not null then 'resolved'
	            when h.status = 'rejected' and r.error_code = 'rejected_by_owner' then 'resolved'
	            else 'open' end,
	       coalesce(rr.resolved_at, case when r.error_code = 'rejected_by_owner' then h.resolved_at end),
	       coalesce(rr.resolved_by, case when r.error_code = 'rejected_by_owner' then h.resolved_by end),
	       coalesce(rr.note, ''),
	       coalesce((select m.display_name from memberships m
	                 where m.business_id = r.business_id
	                   and m.id = coalesce(rr.resolved_by, case when r.error_code = 'rejected_by_owner' then h.resolved_by end)), ''),
	       h.payload
	from sync_receipts r
	left join devices d on d.business_id = r.business_id and d.id = r.device_id
	left join sync_review_resolutions rr on rr.business_id = r.business_id and rr.mutation_id = r.mutation_id
	left join sync_held_mutations h on h.business_id = r.business_id and h.mutation_id = r.mutation_id
	where r.business_id = $1 and r.result in ('rejected', 'needs_review')`

// openExpr is the "open" status of reviewSelect, for filters and counts.
const openExpr = `(rr.mutation_id is null and not (coalesce(h.status, '') = 'rejected' and coalesce(r.error_code, '') = 'rejected_by_owner'))`

func scanReview(row pgx.Row) (api.Review, error) {
	var (
		v       api.Review
		summary []byte
		held    []byte
	)
	err := row.Scan(&v.MutationID, &v.Type, &v.Result, &v.Code, &v.Held, &v.DeviceID, &v.DeviceCode, &v.DeviceName, &v.OutletID,
		&v.DeviceSeq, &v.ReceivedAt, &summary, &v.ActorName, &v.Status, &v.ResolvedAt, &v.ResolvedBy, &v.Note, &v.ResolverName, &held)
	if err != nil {
		return api.Review{}, err
	}
	switch {
	case len(summary) > 0:
		var s api.Summary
		if json.Unmarshal(summary, &s) == nil {
			v.Summary = &s
		}
	case len(held) > 0:
		// Held before the summary column existed: the payload itself is still there.
		s := summarize(api.Mutation{Type: v.Type, Payload: held})
		v.Summary = &s
	}
	return v, nil
}

// ListReviews implements api.Reviews.
func (s *Service) ListReviews(ctx context.Context, businessID uuid.UUID, f api.ReviewFilter) (api.ReviewPage, error) {
	if f.Limit <= 0 {
		f.Limit = api.DefaultReviewPage
	}
	if f.Limit > api.MaxReviewPage {
		f.Limit = api.MaxReviewPage
	}
	page := api.ReviewPage{Items: []api.Review{}}
	err := s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		var (
			where []string
			args  = []any{businessID}
		)
		arg := func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args))
		}
		if f.Outlets != nil {
			where = append(where, "d.outlet_id = any("+arg(f.Outlets)+"::uuid[])")
		}
		scopeWhere := append([]string{}, where...)
		scopeArgs := append([]any{}, args...)

		if f.DeviceID != nil {
			where = append(where, "r.device_id = "+arg(*f.DeviceID))
		}
		if f.Code != "" {
			where = append(where, "r.error_code = "+arg(f.Code))
		}
		if f.Result != "" {
			where = append(where, "r.result = "+arg(f.Result))
		}
		switch f.Status {
		case api.ReviewOpen:
			where = append(where, openExpr)
		case api.ReviewResolved:
			where = append(where, "not "+openExpr)
		}
		// Local days of the business, both included.
		const tz = "(select b.timezone from businesses b where b.id = $1)"
		if f.From != nil {
			where = append(where, "r.received_at >= ("+arg(f.From.Format(time.DateOnly))+"::date)::timestamp at time zone "+tz)
		}
		if f.To != nil {
			where = append(where, "r.received_at < ("+arg(f.To.Format(time.DateOnly))+"::date + 1)::timestamp at time zone "+tz)
		}
		if f.After != nil {
			var at time.Time
			err := tx.QueryRow(ctx, `select received_at from sync_receipts where business_id = $1 and mutation_id = $2`, businessID, *f.After).Scan(&at)
			if errors.Is(err, pgx.ErrNoRows) {
				return apperr.ErrBadRequest.WithDetail("cursor tidak dikenal. Mulai dari halaman pertama.")
			}
			if err != nil {
				return err
			}
			where = append(where, fmt.Sprintf("(r.received_at, r.mutation_id) < (%s, %s::uuid)", arg(at), arg(*f.After)))
		}
		q := reviewSelect + and(where) + " order by r.received_at desc, r.mutation_id desc limit " + arg(f.Limit+1)
		rows, err := tx.Query(ctx, q, args...)
		if err != nil {
			return fmt.Errorf("list reviews: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			v, err := scanReview(rows)
			if err != nil {
				return err
			}
			page.Items = append(page.Items, v)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows.Close()

		// The badge: open items in the caller's outlets (and the outlet asked for), whatever the other filters.
		count := `select count(*) from sync_receipts r
			left join devices d on d.business_id = r.business_id and d.id = r.device_id
			left join sync_review_resolutions rr on rr.business_id = r.business_id and rr.mutation_id = r.mutation_id
			left join sync_held_mutations h on h.business_id = r.business_id and h.mutation_id = r.mutation_id
			where r.business_id = $1 and r.result in ('rejected', 'needs_review') and ` + openExpr + and(scopeWhere)
		return tx.QueryRow(ctx, count, scopeArgs...).Scan(&page.OpenCount)
	})
	if err != nil {
		return api.ReviewPage{}, err
	}
	if len(page.Items) > f.Limit {
		page.Items = page.Items[:f.Limit]
		last := page.Items[f.Limit-1].MutationID
		page.NextCursor = &last
	}
	return page, nil
}

func and(where []string) string {
	if len(where) == 0 {
		return ""
	}
	return " and " + strings.Join(where, " and ")
}

// getReview reads one review in tx; outside the outlets (or another business) it is not found.
func getReview(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, outlets []uuid.UUID, id uuid.UUID) (api.Review, error) {
	q := reviewSelect + " and r.mutation_id = $2"
	args := []any{businessID, id}
	if outlets != nil {
		q += " and d.outlet_id = any($3::uuid[])"
		args = append(args, outlets)
	}
	v, err := scanReview(tx.QueryRow(ctx, q, args...))
	if errors.Is(err, pgx.ErrNoRows) {
		return api.Review{}, apperr.ErrNotFound.WithDetail("Data yang perlu ditinjau tidak ditemukan.")
	}
	if err != nil {
		return api.Review{}, fmt.Errorf("review %s: %w", id, err)
	}
	return v, nil
}

// GetReview implements api.Reviews.
func (s *Service) GetReview(ctx context.Context, businessID uuid.UUID, outlets []uuid.UUID, id uuid.UUID) (api.Review, error) {
	var v api.Review
	err := s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		v, err = getReview(ctx, tx, businessID, outlets, id)
		return err
	})
	return v, err
}

// ResolveReview implements api.Reviews.
func (s *Service) ResolveReview(ctx context.Context, businessID uuid.UUID, outlets []uuid.UUID, id uuid.UUID, note string, by, user uuid.UUID) (api.Review, bool, error) {
	note = strings.TrimSpace(note)
	if utf8.RuneCountInString(note) > api.MaxReviewNote {
		return api.Review{}, false, apperr.ErrValidation.WithField("note", "too_long", fmt.Sprintf("Catatan paling panjang %d huruf.", api.MaxReviewNote))
	}
	var (
		v       api.Review
		changed bool
	)
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		// Lock the receipt so two owners resolving at once write one row and one audit entry.
		if _, err := tx.Exec(ctx, `select 1 from sync_receipts where business_id = $1 and mutation_id = $2 for update`, businessID, id); err != nil {
			return err
		}
		cur, err := getReview(ctx, tx, businessID, outlets, id)
		if err != nil {
			return err
		}
		if cur.Status == api.ReviewResolved {
			v = cur
			return nil
		}
		if cur.Held {
			return ErrHeldNeedsDecision
		}
		var noteArg any
		if note != "" {
			noteArg = note
		}
		if _, err := tx.Exec(ctx, `
			insert into sync_review_resolutions (business_id, mutation_id, note, resolved_by, resolved_at)
			values ($1, $2, $3, $4, $5)`, businessID, id, noteArg, by, s.now()); err != nil {
			return fmt.Errorf("resolve review %s: %w", id, err)
		}
		data, err := json.Marshal(map[string]any{
			"type": cur.Type, "result": cur.Result, "code": cur.Code, "device_id": cur.DeviceID,
			"outlet_id": cur.OutletID, "note": note})
		if err != nil {
			return err
		}
		var userArg any
		if user != uuid.Nil {
			userArg = user
		}
		if _, err := tx.Exec(ctx, `
			insert into audit_log (business_id, actor_membership_id, actor_user_id, device_id, action, target_type, target_id, data)
			values ($1, $2, $3, $4, 'sync.review.resolve', 'mutation', $5, $6)`,
			businessID, by, userArg, cur.DeviceID, id, data); err != nil {
			return fmt.Errorf("audit review %s: %w", id, err)
		}
		changed = true
		v, err = getReview(ctx, tx, businessID, outlets, id)
		return err
	})
	if err != nil {
		return api.Review{}, false, err
	}
	return v, changed, nil
}

package sync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/sync/api"
	"pos/api/internal/platform/apperr"
)

// hold records a mutation from a revoked device without applying it (issue #72). The device is told
// needs_review, so it stops resending; the owner then accepts or rejects it (ResolveHeld).
func (s *Service) hold(ctx context.Context, d api.Device, m api.Mutation) api.Result {
	var res api.Result
	err := s.run.Tx(ctx, d.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
		first, dup, err := s.receipt(ctx, tx, d, m, api.NeedsReview, api.CodeDeviceRevoked)
		if err != nil {
			return err
		}
		if !first {
			res = dup
			return nil
		}
		if _, err := tx.Exec(ctx, `update sync_receipts set from_revoked_device = true, summary = $2 where mutation_id = $1`, m.ID, encodeSummary(m)); err != nil {
			return fmt.Errorf("mark receipt: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			insert into sync_held_mutations (mutation_id, business_id, device_id, device_seq, type, created_at, actor_id, approved_by, approvals, payload, received_at)
			values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
			m.ID, d.BusinessID, d.ID, m.DeviceSeq, m.Type, m.CreatedAt, m.ActorID, m.ApprovedBy, heldApprovals(m.Approvals), []byte(m.Payload), s.now()); err != nil {
			return fmt.Errorf("hold mutation: %w", err)
		}
		res = api.Result{MutationID: m.ID, Outcome: api.NeedsReview, Code: api.CodeDeviceRevoked,
			Message: "Perangkat sudah dicabut. Data diterima untuk ditinjau pemilik dan belum diterapkan."}
		return nil
	})
	if err != nil {
		s.log.Warn("sync push: holding failed", "mutation_id", m.ID, "err", err)
		return api.Result{MutationID: m.ID, Outcome: api.Retry, Code: "temporary_error"}
	}
	return res
}

// ListHeld implements api.Service.
func (s *Service) ListHeld(ctx context.Context, d api.Device, after *uuid.UUID, limit int) (api.HeldPage, error) {
	if limit <= 0 {
		limit = api.DefaultHeldPage
	}
	if limit > api.MaxHeldPage {
		limit = api.MaxHeldPage
	}
	page := api.HeldPage{Items: []api.Held{}}
	err := s.run.ReadTx(ctx, d.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
		// The cursor row is found whatever its status, so a mutation decided after the previous page
		// was cut still marks the place.
		var seq int64
		var from uuid.UUID
		if after != nil {
			err := tx.QueryRow(ctx, `
				select device_seq from sync_held_mutations
				where business_id = $1 and device_id = $2 and mutation_id = $3`, d.BusinessID, d.ID, *after).Scan(&seq)
			if errors.Is(err, pgx.ErrNoRows) {
				return apperr.ErrBadRequest.WithDetail("cursor bukan mutasi ditahan perangkat ini. Mulai dari halaman pertama.")
			}
			if err != nil {
				return err
			}
			from = *after
		}
		rows, err := tx.Query(ctx, `
			select mutation_id, device_seq, type, created_at, received_at, actor_id, payload
			from sync_held_mutations
			where business_id = $1 and device_id = $2 and status = 'held'
			  and ($3::uuid is null or (device_seq, mutation_id) > ($4, $5::uuid))
			order by device_seq, mutation_id
			limit $6`, d.BusinessID, d.ID, after, seq, from, limit+1)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var h api.Held
			if err := rows.Scan(&h.MutationID, &h.DeviceSeq, &h.Type, &h.CreatedAt, &h.ReceivedAt, &h.ActorID, &h.Payload); err != nil {
				return err
			}
			page.Items = append(page.Items, h)
		}
		return rows.Err()
	})
	if err != nil {
		return api.HeldPage{}, err
	}
	if len(page.Items) > limit { // one more than asked tells there is a next page
		page.Items = page.Items[:limit]
		last := page.Items[limit-1].MutationID
		page.NextCursor = &last
	}
	return page, nil
}

// ResolveHeld implements api.Service.
func (s *Service) ResolveHeld(ctx context.Context, d api.Device, ids []uuid.UUID, accept bool, by uuid.UUID) (api.Resolved, error) {
	if len(ids) > api.MaxBatch {
		return api.Resolved{}, apperr.New(apperr.KindUnprocessable, "batch_too_large", "Terlalu banyak mutasi dalam satu permintaan").
			WithDetail("Maksimal %d mutasi per permintaan.", api.MaxBatch)
	}
	// d is the device as the owner's side knows it: it is no longer a live caller, so the handlers
	// of an accepted mutation see it as a normal device of its outlet.
	d.Revoked = false

	if len(ids) == 0 {
		// Everything held, but never more than one batch: the rest stays held and is reported in
		// Remaining, so one request cannot run for as long as a device has held mutations.
		var err error
		if ids, err = s.heldIDs(ctx, d, api.MaxBatch); err != nil {
			return api.Resolved{}, err
		}
	} else {
		var err error
		if ids, err = s.orderOwned(ctx, d, ids); err != nil {
			return api.Resolved{}, err
		}
	}

	// Oldest first, so the effects keep the order the device made them in.
	results := make([]api.Result, 0, len(ids))
	for _, id := range ids {
		var res api.Result
		err := s.run.Tx(ctx, d.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
			var err error
			res, err = s.resolveOne(ctx, tx, d, id, accept, by)
			return err
		})
		if err != nil {
			s.log.Warn("held mutation: resolve failed", "mutation_id", id, "err", err)
			res = api.Result{MutationID: id, Outcome: api.Retry, Code: "temporary_error"}
		}
		results = append(results, res)
	}
	remaining, err := s.countHeld(ctx, d)
	if err != nil {
		return api.Resolved{}, err
	}
	return api.Resolved{Results: results, Remaining: remaining}, nil
}

// heldIDs returns the ids of the oldest held mutations of the device, at most limit of them.
func (s *Service) heldIDs(ctx context.Context, d api.Device, limit int) ([]uuid.UUID, error) {
	var out []uuid.UUID
	err := s.run.ReadTx(ctx, d.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			select mutation_id from sync_held_mutations
			where business_id = $1 and device_id = $2 and status = 'held'
			order by device_seq limit $3`, d.BusinessID, d.ID, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				return err
			}
			out = append(out, id)
		}
		return rows.Err()
	})
	return out, err
}

// countHeld is how many mutations of the device still wait for the owner.
func (s *Service) countHeld(ctx context.Context, d api.Device) (int, error) {
	var n int
	err := s.run.ReadTx(ctx, d.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			select count(*) from sync_held_mutations
			where business_id = $1 and device_id = $2 and status = 'held'`, d.BusinessID, d.ID).Scan(&n)
	})
	return n, err
}

// orderOwned checks that every id is a held-or-decided mutation of this device and returns the
// distinct ids in device_seq order.
func (s *Service) orderOwned(ctx context.Context, d api.Device, ids []uuid.UUID) ([]uuid.UUID, error) {
	var out []uuid.UUID
	err := s.run.ReadTx(ctx, d.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			select mutation_id from sync_held_mutations
			where business_id = $1 and device_id = $2 and mutation_id = any($3)
			order by device_seq`, d.BusinessID, d.ID, ids)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				return err
			}
			out = append(out, id)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	distinct := map[uuid.UUID]bool{}
	for _, id := range ids {
		distinct[id] = true
	}
	if len(out) != len(distinct) {
		return nil, apperr.ErrNotFound.WithDetail("Salah satu mutasi bukan milik perangkat ini atau tidak pernah ditahan.")
	}
	return out, nil
}

func (s *Service) resolveOne(ctx context.Context, tx pgx.Tx, d api.Device, id uuid.UUID, accept bool, by uuid.UUID) (api.Result, error) {
	var (
		m         api.Mutation
		status    string
		approvals []byte
	)
	m.ID = id
	err := tx.QueryRow(ctx, `
		select device_seq, type, created_at, actor_id, approved_by, approvals, payload, status
		from sync_held_mutations
		where mutation_id = $1 and business_id = $2 and device_id = $3
		for update`, id, d.BusinessID, d.ID).Scan(&m.DeviceSeq, &m.Type, &m.CreatedAt, &m.ActorID, &m.ApprovedBy, &approvals, &m.Payload, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return api.Result{MutationID: id, Outcome: api.Rejected, Code: "not_held"}, nil
	}
	if err != nil {
		return api.Result{}, err
	}
	if len(approvals) > 0 {
		if err := json.Unmarshal(approvals, &m.Approvals); err != nil {
			return api.Result{}, fmt.Errorf("held approvals of %s: %w", id, err)
		}
	}
	if status != "held" {
		return api.Result{MutationID: id, Outcome: api.Duplicate}, nil // decided before: nothing to do again
	}

	now := s.now()
	if !accept {
		if _, err := tx.Exec(ctx, `update sync_receipts set result = 'rejected', error_code = $2 where mutation_id = $1`, id, api.CodeRejectedByOwner); err != nil {
			return api.Result{}, err
		}
		if err := markResolved(ctx, tx, id, "rejected", now, by); err != nil {
			return api.Result{}, err
		}
		return api.Result{MutationID: id, Outcome: api.Rejected, Code: api.CodeRejectedByOwner}, nil
	}

	// Accept: the receipt goes back to "applied" and the normal path decides what it really is.
	if _, err := tx.Exec(ctx, `update sync_receipts set result = 'applied', error_code = null where mutation_id = $1`, id); err != nil {
		return api.Result{}, err
	}
	res, err := s.execute(ctx, tx, d, m)
	if err != nil {
		return api.Result{}, err // temporary: everything, the status too, is undone and can be retried
	}
	final := "accepted"
	if res.Outcome == api.Rejected {
		final = "rejected" // the owner agreed, but the domain refuses it (bad data): it stays refused
	}
	if err := markResolved(ctx, tx, id, final, now, by); err != nil {
		return api.Result{}, err
	}
	return res, nil
}

func markResolved(ctx context.Context, tx pgx.Tx, id uuid.UUID, status string, at time.Time, by uuid.UUID) error {
	var resolver any
	if by != uuid.Nil {
		resolver = by
	}
	_, err := tx.Exec(ctx, `update sync_held_mutations set status = $2, resolved_at = $3, resolved_by = $4 where mutation_id = $1`, id, status, at, resolver)
	return err
}

// heldApprovals is the approvals column of a held mutation: null when there are none.
func heldApprovals(a []api.Approval) []byte {
	if len(a) == 0 {
		return nil
	}
	b, _ := json.Marshal(a)
	return b
}

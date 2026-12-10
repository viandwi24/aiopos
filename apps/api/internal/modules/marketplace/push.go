package marketplace

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/modules/marketplace/api"
	"pos/api/internal/modules/marketplace/provider"
	"pos/api/internal/modules/marketplace/store"
	"pos/api/internal/platform/events"
	"pos/api/internal/platform/tenant"
)

// WorkerJob is the name of the job on internal/platform/jobs.
const WorkerJob = "marketplace.push"

// handleStockMovement queues a push for every listing mapped to the variant that moved, in a shop that sells from
// the outlet of the movement. It only writes queue rows, so a redelivery is harmless (the job is merged by
// listing) and the dispatcher's own transaction stays small. The quantity is read at push time, never from the
// event, so a late or repeated event cannot push a stale number.
func handleStockMovement(ctx context.Context, tx pgx.Tx, ev events.Event) error {
	var p struct {
		VariantID uuid.UUID `json:"variant_id"`
	}
	if err := json.Unmarshal(ev.Payload, &p); err != nil || p.VariantID == uuid.Nil {
		return fmt.Errorf("%s %s: payload tanpa variant_id", ev.Type, ev.ID)
	}
	if !ev.OutletID.Valid {
		return nil
	}
	now := time.Now().UTC()
	_, err := store.New(tx).EnqueuePushForVariant(ctx, store.EnqueuePushForVariantParams{
		BusinessID: ev.BusinessID, VariantID: nullUUID(p.VariantID), OutletID: ev.OutletID.UUID,
		NotBefore: now.Add(Debounce), Now: now, MaxDelaySecs: int32(MaxDelay / time.Second),
	})
	return err
}

func (s *Service) enqueueListing(ctx context.Context, q *store.Queries, businessID, listingID uuid.UUID, force bool) error {
	now := s.now().UTC()
	nb := now.Add(Debounce)
	if force {
		nb = now
	}
	if err := q.EnqueuePushForListing(ctx, store.EnqueuePushForListingParams{
		BusinessID: businessID, ListingID: listingID, Force: force, NotBefore: nb, Now: now, MaxDelaySecs: int32(MaxDelay / time.Second),
	}); err != nil {
		return fmt.Errorf("enqueue marketplace push: %w", err)
	}
	return nil
}

func (s *Service) enqueueShop(ctx context.Context, q *store.Queries, businessID, shopID uuid.UUID) error {
	now := s.now().UTC()
	if _, err := q.EnqueuePushForShop(ctx, store.EnqueuePushForShopParams{
		BusinessID: businessID, ShopID: shopID, NotBefore: now.Add(Debounce), Now: now,
	}); err != nil {
		return fmt.Errorf("enqueue marketplace shop push: %w", err)
	}
	return nil
}

// available is the quantity to show on the marketplace: whole units on hand minus the owner's buffer, never below zero.
func available(onHandWhole int64, buffer int32) int {
	n := onHandWhole - int64(buffer)
	if n < 0 {
		return 0
	}
	if n > 1_000_000_000 {
		n = 1_000_000_000
	}
	return int(n)
}

func backoff(attempts int32) time.Duration {
	d := BackoffMax
	if attempts < 6 {
		if x := BackoffBase << attempts; x < d {
			d = x
		}
	}
	return d
}

type pushWork struct {
	jobID      uuid.UUID
	rev        int64
	force      bool
	attempts   int32
	c          store.PushContextRow
	qty        int
	idempotent string
}

// RunWorker is one pass of the job: for every business whose module is on, take the due push jobs, read the
// quantity now, push it and record the result. It returns how many pushes the provider took. Two workers at once
// do no harm: a claimed job is locked and a push repeats its idempotency key.
func (s *Service) RunWorker(ctx context.Context) (int, error) {
	if s.provider == nil {
		return 0, nil
	}
	var businesses []uuid.UUID
	err := s.run.ScanBusinessesTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select scan_business_ids()`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				return err
			}
			businesses = append(businesses, id)
		}
		return rows.Err()
	})
	if err != nil {
		return 0, fmt.Errorf("marketplace scan businesses: %w", err)
	}
	total := 0
	var firstErr error
	for _, b := range businesses {
		n, err := s.workBusiness(ctx, b)
		total += n
		if err != nil && firstErr == nil {
			firstErr = fmt.Errorf("marketplace business %s: %w", b, err)
		}
	}
	return total, firstErr
}

func (s *Service) workBusiness(ctx context.Context, businessID uuid.UUID) (int, error) {
	var work []pushWork
	err := s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		now := s.now().UTC()
		lock := now.Add(LockFor)
		jobs, err := q.ClaimPushJobs(ctx, store.ClaimPushJobsParams{BusinessID: businessID, Now: now, LockUntil: &lock, Lim: ClaimPerRun})
		if err != nil {
			return fmt.Errorf("claim push jobs: %w", err)
		}
		for _, j := range jobs {
			c, err := q.PushContext(ctx, store.PushContextParams{BusinessID: businessID, ListingID: j.ListingID})
			if err != nil {
				return fmt.Errorf("push context: %w", err)
			}
			if !c.VariantID.Valid || !c.SyncEnabled || c.ShopArchivedAt != nil || !c.TrackStock {
				// Nothing to push (unmapped, switched off, shop archived, stock not tracked): the job has no purpose.
				if err := q.DeletePushJob(ctx, store.DeletePushJobParams{BusinessID: businessID, ID: j.ID}); err != nil {
					return err
				}
				continue
			}
			qty := available(c.OnHandWhole, c.BufferQty)
			work = append(work, pushWork{
				jobID: j.ID, rev: j.Rev, force: j.Force, attempts: j.Attempts, c: c, qty: qty,
				idempotent: fmt.Sprintf("%s:%d:%d", j.ListingID, qty, c.PushSeq+1),
			})
		}
		return nil
	})
	if isCode(err, api.ErrNotActive.Code()) {
		return 0, nil // a business that switched the module off is simply not worked
	}
	if err != nil {
		return 0, err
	}
	pushed := 0
	for _, w := range work {
		ok, err := s.push(ctx, businessID, w)
		if ok {
			pushed++
		}
		if err != nil {
			return pushed, err
		}
	}
	return pushed, nil
}

func isCode(err error, code string) bool {
	var ae interface{ Code() string }
	return errors.As(err, &ae) && ae.Code() == code
}

// push sends one claimed job and records what happened. It reports true when the provider took a quantity.
func (s *Service) push(ctx context.Context, businessID uuid.UUID, w pushWork) (bool, error) {
	ctx = tenant.WithBusiness(ctx, businessID)
	listingID := w.c.ListingID
	record := func(q *store.Queries, status, errText string) error {
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		var e pgtype.Text
		if errText != "" {
			e = text(truncate(errText, 300))
		}
		return q.InsertPushLog(ctx, store.InsertPushLogParams{
			ID: id, BusinessID: businessID, ListingID: listingID, IdempotencyKey: w.idempotent, Qty: int32(w.qty),
			Status: status, Attempt: w.attempts + 1, Error: e, At: s.now().UTC(),
		})
	}
	// Same quantity as the last successful push: nothing to tell the marketplace (a manual push still does).
	if !w.force && w.c.PushStatus == api.PushOK && w.c.LastPushedQty.Valid && int(w.c.LastPushedQty.Int32) == w.qty {
		return false, s.finish(ctx, businessID, w, func(q *store.Queries) error { return record(q, "skipped", "") })
	}

	var perr error
	if s.provider.Code() != w.c.ProviderCode {
		perr = fmt.Errorf("%w: penyedia %s tidak menyala", provider.ErrPermanent, w.c.ProviderCode)
	} else {
		perr = s.provider.PushStock(ctx, provider.PushRequest{
			ShopRef: w.c.ShopRef, ListingRef: w.c.ListingRef, Qty: w.qty, IdempotencyKey: w.idempotent,
		})
	}
	now := s.now().UTC()
	if perr == nil {
		return true, s.finish(ctx, businessID, w, func(q *store.Queries) error {
			if err := record(q, "ok", ""); err != nil {
				return err
			}
			return q.MarkListingPush(ctx, store.MarkListingPushParams{
				BusinessID: businessID, ID: listingID, PushStatus: api.PushOK, LastPushedQty: pgtype.Int4{Int32: int32(w.qty), Valid: true}, At: &now,
			})
		})
	}
	dead := errors.Is(perr, provider.ErrPermanent) || w.attempts+1 >= MaxAttempts
	msg := truncate(perr.Error(), 300)
	return false, s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		if err := record(q, "failed", msg); err != nil {
			return err
		}
		if err := q.MarkListingPush(ctx, store.MarkListingPushParams{
			BusinessID: businessID, ID: listingID, PushStatus: api.PushFailed, LastPushedQty: w.c.LastPushedQty, At: &now, LastPushError: text(msg),
		}); err != nil {
			return err
		}
		return q.FailPushJob(ctx, store.FailPushJobParams{
			BusinessID: businessID, ID: w.jobID, NotBefore: now.Add(backoff(w.attempts)), Dead: dead, LastError: text(msg),
		})
	})
}

// finish writes the result of a good (or skipped) push and removes the job, unless a newer enqueue arrived while
// it was pushing (rev moved): then the job stays and runs again.
func (s *Service) finish(ctx context.Context, businessID uuid.UUID, w pushWork, write func(q *store.Queries) error) error {
	return s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		if err := write(q); err != nil {
			return err
		}
		n, err := q.DeletePushJobIfRev(ctx, store.DeletePushJobIfRevParams{BusinessID: businessID, ID: w.jobID, Rev: w.rev})
		if err != nil {
			return err
		}
		if n == 0 {
			return q.UnlockPushJob(ctx, store.UnlockPushJobParams{BusinessID: businessID, ID: w.jobID})
		}
		return nil
	})
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

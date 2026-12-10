package integrations

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/integrations/api"
	"pos/api/internal/core/integrations/store"
)

// The delivery job (docs/specs/public-api.md "Pengiriman").
const (
	WorkerJob     = "webhooks.deliver"
	WorkerEvery   = 5 * time.Second
	WorkerTimeout = 2 * time.Minute

	batchPerBusiness = 20
	businessesPerRun = 50
	parallel         = 8
	leaseFor         = 3 * time.Minute // longer than WorkerTimeout: a lease never ends while its run is alive
	baseBackoff      = 30 * time.Second
	maxBackoff       = 6 * time.Hour
	requestTimeout   = 10 * time.Second
	maxResponseRead  = 64 << 10
)

// Backoff is the wait after the n-th failed attempt (n starts at 1): 30s, 1m, 2m, 4m, ... capped at 6h.
func Backoff(n int) time.Duration {
	d := baseBackoff
	for i := 1; i < n && d < maxBackoff; i++ {
		d *= 2
	}
	return min(d, maxBackoff)
}

// claim is a delivery taken by the job (or by SendTest) for one HTTP attempt.
type claim struct {
	ID         uuid.UUID
	EndpointID uuid.UUID
	EventID    uuid.UUID
	EventType  string
	Payload    []byte
	Attempts   int
}

// RunWorker is one pass of the job: for every business with a delivery due, lease a batch, send each outside
// any transaction, and record the results. It returns how many deliveries were attempted.
func (s *Service) RunWorker(ctx context.Context) (int, error) {
	var businesses []uuid.UUID
	err := s.run.ScanBusinessesTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select scan_webhook_due_businesses($1, $2)`, s.now(), businessesPerRun)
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
		return 0, fmt.Errorf("webhooks scan: %w", err)
	}
	total := 0
	var firstErr error
	for _, b := range businesses {
		if ctx.Err() != nil {
			return total, ctx.Err()
		}
		n, err := s.workBusiness(ctx, b)
		total += n
		if err != nil && firstErr == nil {
			firstErr = fmt.Errorf("webhooks business %s: %w", b, err)
		}
	}
	return total, firstErr
}

func (s *Service) workBusiness(ctx context.Context, businessID uuid.UUID) (int, error) {
	var claimed []claim
	err := s.tx(ctx, businessID, func(ctx context.Context, q *store.Queries) error {
		now := s.now()
		lease := now.Add(leaseFor)
		rows, err := q.ClaimDueDeliveries(ctx, store.ClaimDueDeliveriesParams{LeaseUntil: &lease, BusinessID: businessID, Now: now, Batch: batchPerBusiness})
		if err != nil {
			return fmt.Errorf("claim deliveries: %w", err)
		}
		for _, r := range rows {
			claimed = append(claimed, claim{ID: r.ID, EndpointID: r.EndpointID, EventID: r.EventID, EventType: r.EventType, Payload: r.Payload, Attempts: int(r.Attempts)})
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		firstErr error
		sem      = make(chan struct{}, parallel)
	)
	for _, c := range claimed {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			if err := s.attempt(ctx, businessID, c); err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return len(claimed), firstErr
}

// outcome is the result of one HTTP attempt: no body or header of the answer is kept.
type outcome struct {
	ok       bool
	status   int
	errCode  string
	duration time.Duration
}

// attempt sends one claimed delivery and records the result. The HTTP call runs outside any transaction.
func (s *Service) attempt(ctx context.Context, businessID uuid.UUID, c claim) error {
	var (
		endpoint store.WebhookEndpoint
		enc      []byte
	)
	startedAt := s.now()
	err := s.tx(ctx, businessID, func(ctx context.Context, q *store.Queries) error {
		var err error
		endpoint, err = q.GetWebhook(ctx, store.GetWebhookParams{BusinessID: businessID, ID: c.EndpointID})
		if err != nil {
			return err
		}
		enc, err = q.GetWebhookSecret(ctx, store.GetWebhookSecretParams{BusinessID: businessID, ID: c.EndpointID})
		return err
	})
	if err != nil {
		return fmt.Errorf("read webhook %s: %w", c.EndpointID, err)
	}
	var res outcome
	if secret, err := s.open(c.EndpointID, enc); err != nil {
		res = outcome{errCode: "secret_unreadable"}
	} else {
		res = s.send(ctx, endpoint.Url, secret, c)
	}
	if ctx.Err() != nil && !res.ok {
		// The server is stopping: the call was cut short by us, not by the receiver. Nothing is recorded, the
		// lease ends by itself and the delivery is tried again, without a failure counted against the endpoint.
		return nil
	}
	return s.record(ctx, businessID, endpoint, c, res, startedAt)
}

func (s *Service) send(ctx context.Context, url, secret string, c claim) outcome {
	began := time.Now()
	finish := func(o outcome) outcome { o.duration = time.Since(began); return o }
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(c.Payload))
	if err != nil {
		return finish(outcome{errCode: "connect_failed"})
	}
	ts := s.now().Unix()
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "POS-Webhooks/1")
	req.Header.Set(HeaderEvent, c.EventType)
	req.Header.Set(HeaderDelivery, c.ID.String())
	req.Header.Set(HeaderTimestamp, fmt.Sprint(ts))
	req.Header.Set(HeaderSignature, Sign(secret, ts, c.Payload))
	resp, err := s.client.Do(req)
	if err != nil {
		var ne net.Error
		switch {
		case errors.Is(err, errBlockedAddress):
			return finish(outcome{errCode: "blocked_address"})
		case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()):
			return finish(outcome{errCode: "timeout"})
		}
		return finish(outcome{errCode: "connect_failed"})
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxResponseRead)) // read a little so the connection ends cleanly; the body is never kept
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return finish(outcome{ok: true, status: resp.StatusCode})
	case resp.StatusCode >= 300 && resp.StatusCode < 400:
		return finish(outcome{status: resp.StatusCode, errCode: "redirect_not_followed"})
	}
	return finish(outcome{status: resp.StatusCode, errCode: fmt.Sprintf("http_%d", resp.StatusCode)})
}

// record writes the attempt, the new state of the delivery and the failure count of the endpoint in one
// transaction, and switches an endpoint off after too many failures in a row.
func (s *Service) record(ctx context.Context, businessID uuid.UUID, endpoint store.WebhookEndpoint, c claim, res outcome, startedAt time.Time) error {
	return s.tx(context.WithoutCancel(ctx), businessID, func(ctx context.Context, q *store.Queries) error {
		no := c.Attempts + 1
		attemptID, err := newID()
		if err != nil {
			return err
		}
		code := pgtype.Int4{Int32: int32(res.status), Valid: res.status != 0}
		if err := q.InsertAttempt(ctx, store.InsertAttemptParams{ID: attemptID, BusinessID: businessID, DeliveryID: c.ID, AttemptNo: int32(no),
			StartedAt: startedAt, DurationMs: int32(res.duration.Milliseconds()), StatusCode: code, ErrorCode: pgText(res.errCode)}); err != nil {
			return fmt.Errorf("insert attempt: %w", err)
		}
		save := store.SaveDeliveryResultParams{BusinessID: businessID, ID: c.ID, Attempts: int32(no), LastStatusCode: code, LastError: pgText(res.errCode)}
		if res.ok {
			now := s.now()
			save.Status, save.NextAttemptAt, save.DeliveredAt = api.DeliveryDelivered, now, &now
			if err := q.SaveDeliveryResult(ctx, save); err != nil {
				return fmt.Errorf("save delivery: %w", err)
			}
			return q.ResetWebhookFailures(ctx, store.ResetWebhookFailuresParams{BusinessID: businessID, ID: c.EndpointID})
		}
		save.Status = api.DeliveryFailed
		save.NextAttemptAt = s.now().Add(Backoff(no))
		if no >= api.MaxDeliveryAttempts || c.EventType == api.EventPing {
			save.Status = api.DeliveryDead // a test is never retried on its own
		}
		if err := q.SaveDeliveryResult(ctx, save); err != nil {
			return fmt.Errorf("save delivery: %w", err)
		}
		// Only real failures of a live delivery count toward switching an endpoint off: not a test ping (the owner
		// is watching it) and not a secret we cannot read (our problem; the owner must rotate it).
		if c.EventType == api.EventPing || res.errCode == "secret_unreadable" {
			return nil
		}
		bumped, err := q.BumpWebhookFailures(ctx, store.BumpWebhookFailuresParams{BusinessID: businessID, ID: c.EndpointID})
		if err != nil {
			return fmt.Errorf("bump failures: %w", err)
		}
		if bumped.ConsecutiveFailures >= api.AutoDisableAfter && bumped.Status == api.StatusActive {
			if _, err := q.SetWebhookStatus(ctx, store.SetWebhookStatusParams{BusinessID: businessID, ID: c.EndpointID, Status: api.StatusDisabled, Reason: api.DisabledAutoFailures}); err != nil {
				return fmt.Errorf("auto disable: %w", err)
			}
			return audit(ctx, q, businessID, api.Actor{}, api.AuditWebhookDisabled, api.TargetWebhook, c.EndpointID,
				map[string]any{"url": endpoint.Url, "consecutive_failures": bumped.ConsecutiveFailures})
		}
		return nil
	})
}

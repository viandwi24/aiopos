package payments

// Provider refunds (CORE-38, docs/architecture/payments.md section 5, migration 0072).
//
// The cashier records a refund offline and it syncs as the mutation refund.create. The sale side never waits for
// the provider: refunds, refund_lines and refund_payments are written as before (append-only, ADR-0007). The core
// publishes refund.created in the same transaction, and this package reacts to it: for the QRIS part of the refund
// it queues one row per paid charge (payment_provider_refunds) and a job asks the provider to give the money back,
// with an Idempotency-Key that is the row id (a uuid v5 of refund and charge, the same on every replay). Piti live
// refunds are processed by Piti by hand and drawn from the unsettled balance, so "pending" is a normal answer and
// the job polls until the provider says succeeded or failed. Anything the server cannot finish alone ends as
// needs_attention with an audit row, for the owner to settle with the provider.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/payments/api"
	"pos/api/internal/core/payments/provider"
	"pos/api/internal/core/payments/store"
	"pos/api/internal/platform/events"
)

// Names of the subscription and the job (registered in cmd/api).
const (
	RefundSubscriptionName = "payments.provider_refunds"
	RefundWorkerJob        = "payments.provider_refunds"
	RefundWorkerEvery      = time.Minute
	RefundWorkerTimeout    = 2 * time.Minute
)

const (
	refundBatch       = 20
	refundBusinesses  = 50
	refundLease       = 2 * time.Minute
	refundMaxAge      = 7 * 24 * time.Hour // since the row was created: then the owner is asked to look (Piti live refunds are manual)
	refundMaxAttempts = 5                  // new asks (new keys) after the provider said the refund failed
	refundBaseBackoff = 30 * time.Second
	refundPollBackoff = 10 * time.Minute
	refundMaxBackoff  = 6 * time.Hour
)

// Statuses of a provider refund.
const (
	RefundQueued         = "queued"
	RefundPending        = "pending"
	RefundSucceeded      = "succeeded"
	RefundFailed         = "failed"
	RefundNeedsAttention = "needs_attention"
	RefundRetried        = "retried" // a definite answer ended this row and a new attempt row took over
)

// AuditProviderRefundAttention is written when a provider refund needs the owner (docs/architecture/auth-and-roles.md).
const (
	AuditProviderRefundAttention = "payment.provider_refund_attention"
	AuditProviderRefundRetry     = "payment.provider_refund_retry"
)

// RefundSubscription is the core reaction (module "", always on) to refund.created.
func (s *IntentService) RefundSubscription() events.Subscription {
	return events.Subscription{Name: RefundSubscriptionName, Types: []string{"refund.created"}, Handle: s.queueProviderRefunds}
}

type refundCreated struct {
	RefundID uuid.UUID `json:"refund_id"`
	OrderID  uuid.UUID `json:"order_id"`
	Payments []struct {
		MethodCode string `json:"method_code"`
		Amount     int64  `json:"amount"`
	} `json:"payments"`
}

// providerRefundID is the id of the row and the provider's idempotency key: the same refund of the same charge is
// always the same id, so a replayed event or a second subscriber run can only meet the row it made.
func providerRefundID(refundID, intentID uuid.UUID, attempt int) uuid.UUID {
	if attempt <= 1 {
		return uuid.NewSHA1(refundID, intentID[:])
	}
	return uuid.NewSHA1(refundID, append(intentID[:len(intentID):len(intentID)], byte(attempt)))
}

func (s *IntentService) queueProviderRefunds(ctx context.Context, tx pgx.Tx, ev events.Event) error {
	var in refundCreated
	if err := json.Unmarshal(ev.Payload, &in); err != nil || in.RefundID == uuid.Nil || in.OrderID == uuid.Nil {
		return nil // not a refund this package understands; nothing to ask of a provider
	}
	q := store.New(tx)
	codes, err := q.ListQRISMethodCodes(ctx, ev.BusinessID)
	if err != nil {
		return fmt.Errorf("list qris methods: %w", err)
	}
	var left int64
	for _, p := range in.Payments {
		if slices.Contains(codes, p.MethodCode) {
			left += p.Amount
		}
	}
	if left <= 0 {
		return nil
	}
	intents, err := q.ListCapturedIntentsOfOrder(ctx, store.ListCapturedIntentsOfOrderParams{BusinessID: ev.BusinessID, OrderID: uuid.NullUUID{UUID: in.OrderID, Valid: true}})
	if err != nil {
		return fmt.Errorf("list charges of order: %w", err)
	}
	for _, it := range intents {
		if left <= 0 {
			break
		}
		// Only adapters that can refund through an API are asked; the others stay a manual return (section 5).
		if _, ok := s.reg.get(it.ProviderCode).(provider.Refunder); !ok {
			continue
		}
		room := it.CapturedAmount.Int64 - it.Asked
		take := min(left, room)
		if take <= 0 {
			continue
		}
		n, err := q.InsertProviderRefund(ctx, store.InsertProviderRefundParams{
			ID: providerRefundID(in.RefundID, it.ID, 1), Attempt: 1, BusinessID: ev.BusinessID, RefundID: in.RefundID, IntentID: it.ID,
			ProviderCode: it.ProviderCode, ProviderRef: it.ProviderRef.String, Amount: take, NextAttemptAt: s.opt.Now(),
		})
		if err != nil {
			return fmt.Errorf("queue provider refund: %w", err)
		}
		if n > 0 {
			left -= take
		}
	}
	if left > 0 {
		s.opt.Log.Info("part of a QRIS refund has no refundable charge at a provider, it stays a manual return",
			"business_id", ev.BusinessID, "refund_id", in.RefundID, "amount", left)
	}
	return nil
}

// RunRefundWorker is one pass of the job: for every business with a provider refund due, lease a batch and ask or
// poll the provider outside any transaction, then record the answer. It returns how many rows it worked.
func (s *IntentService) RunRefundWorker(ctx context.Context) (int, error) {
	var businesses []uuid.UUID
	err := s.run.ScanBusinessesTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select scan_provider_refund_due_businesses($1, $2)`, s.opt.Now(), refundBusinesses)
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
		return 0, fmt.Errorf("provider refunds scan: %w", err)
	}
	total := 0
	var firstErr error
	for _, b := range businesses {
		if ctx.Err() != nil {
			return total, ctx.Err()
		}
		n, err := s.workRefunds(ctx, b)
		total += n
		if err != nil && firstErr == nil {
			firstErr = fmt.Errorf("provider refunds of %s: %w", b, err)
		}
	}
	return total, firstErr
}

func (s *IntentService) workRefunds(ctx context.Context, businessID uuid.UUID) (int, error) {
	var claimed []store.PaymentProviderRefund
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		now := s.opt.Now()
		lease := now.Add(refundLease)
		var err error
		claimed, err = store.New(tx).ClaimDueProviderRefunds(ctx, store.ClaimDueProviderRefundsParams{LeaseUntil: &lease, BusinessID: businessID, Now: now, Batch: refundBatch})
		return err
	})
	if err != nil {
		return 0, fmt.Errorf("claim provider refunds: %w", err)
	}
	var firstErr error
	for _, r := range claimed {
		if err := s.workRefund(ctx, businessID, r); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return len(claimed), firstErr
}

// outcome is what one attempt decided for a row.
type outcome struct {
	status   string
	refRef   string
	err      string // for last_error; never a key or secret
	delay    time.Duration
	tried    int32
	attn     bool // write the audit row
	attnWhy  string
	definite bool // the provider gave a definite answer: a new ask needs a new key
	respawn  bool // end this row and queue a new attempt (a new key) after delay
}

func (s *IntentService) workRefund(ctx context.Context, businessID uuid.UUID, r store.PaymentProviderRefund) error {
	var p provider.Provider
	var bindErr error
	if err := s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		p, bindErr = s.bind(ctx, tx, businessID, r.ProviderCode)
		return nil
	}); err != nil {
		return fmt.Errorf("bind %s: %w", r.ProviderCode, err)
	}
	o := s.attempt(ctx, p, bindErr, r)
	return s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		next := s.opt.Now().Add(o.delay)
		if err := q.FinishProviderRefund(ctx, store.FinishProviderRefundParams{
			Status: o.status, ProviderRefundRef: pgtype.Text{String: o.refRef, Valid: o.refRef != ""}, AttemptsAdded: o.tried,
			NextAttemptAt: next, LastError: pgtype.Text{String: o.err, Valid: o.err != ""}, Definite: o.definite, BusinessID: businessID, ID: r.ID,
		}); err != nil {
			return fmt.Errorf("finish provider refund: %w", err)
		}
		if o.respawn {
			if err := q.SetProviderRefundRetried(ctx, store.SetProviderRefundRetriedParams{BusinessID: businessID, ID: r.ID}); err != nil {
				return err
			}
			if _, err := q.InsertProviderRefund(ctx, store.InsertProviderRefundParams{ID: providerRefundID(r.RefundID, r.IntentID, int(r.Attempt)+1),
				BusinessID: businessID, RefundID: r.RefundID, IntentID: r.IntentID, ProviderCode: r.ProviderCode, ProviderRef: r.ProviderRef,
				Amount: r.Amount, Attempt: r.Attempt + 1, NextAttemptAt: next}); err != nil {
				return fmt.Errorf("queue the next attempt: %w", err)
			}
		}
		if !o.attn {
			return nil
		}
		s.opt.Log.Warn("provider refund needs the owner", "business_id", businessID, "refund_id", r.RefundID, "provider", r.ProviderCode, "reason", o.attnWhy)
		raw, _ := json.Marshal(map[string]any{"refund_id": r.RefundID, "intent_id": r.IntentID, "provider": r.ProviderCode, "amount": r.Amount, "reason": o.attnWhy})
		return q.InsertAuditLog(ctx, store.InsertAuditLogParams{BusinessID: businessID, Action: AuditProviderRefundAttention,
			TargetType: pgtype.Text{String: "payment_provider_refund", Valid: true}, TargetID: uuid.NullUUID{UUID: r.ID, Valid: true}, Data: raw})
	})
}

func backoff(base time.Duration, n int32) time.Duration {
	d := base
	for i := int32(1); i < n && d < refundMaxBackoff; i++ {
		d *= 2
	}
	return min(d, refundMaxBackoff)
}

// transientRefundError says whether the provider's answer is one that can pass: a rate limit, a server fault, a
// balance that is not there yet (Piti takes refunds from the unsettled balance, which fills up), or an ask still
// being processed. Everything else (a bad amount, a refused key, a payment that cannot be refunded) is definite.
func transientRefundError(err error) bool {
	var pe *provider.PitiError
	if errors.As(err, &pe) {
		switch {
		case pe.Status == 429 || pe.Status >= 500:
			return true
		case pe.Status == 422 && pe.Code == "insufficient_balance":
			return true
		case pe.Status == 409 && pe.Code == "idempotency_in_progress":
			return true
		}
		return false
	}
	return !errors.Is(err, provider.ErrRejected) && !errors.Is(err, provider.ErrNotConfigured)
}

func (s *IntentService) attempt(ctx context.Context, p provider.Provider, bindErr error, r store.PaymentProviderRefund) outcome {
	expired := !r.CreatedAt.IsZero() && s.opt.Now().Sub(r.CreatedAt) > refundMaxAge
	attention := func(why string, definite bool) outcome {
		return outcome{status: RefundNeedsAttention, err: why, tried: 1, delay: 24 * time.Hour, attn: true, attnWhy: why, definite: definite}
	}
	retry := func(why string, delay time.Duration) outcome {
		if expired {
			return attention("Penyedia belum menyelesaikan refund ini setelah 7 hari: "+why, r.Definite)
		}
		return outcome{status: r.Status, err: why, tried: 1, delay: delay, definite: r.Definite}
	}
	if bindErr != nil {
		if errors.Is(bindErr, api.ErrAccountNotReady) {
			return attention("Akun penyedia usaha ini tidak aktif lagi; refund harus diselesaikan langsung dengan penyedia.", false)
		}
		return retry("akun penyedia belum bisa dibuka", backoff(refundBaseBackoff, r.Attempts+1))
	}
	var res provider.RefundResult
	var err error
	if r.ProviderRefundRef.Valid {
		q, ok := p.(provider.RefundQuerier)
		if !ok {
			return attention("Penyedia tidak bisa dicek status refund-nya.", false)
		}
		res, err = q.QueryRefund(ctx, r.ProviderRef, r.ProviderRefundRef.String)
	} else {
		rf, ok := p.(provider.Refunder)
		if !ok {
			return attention("Penyedia tidak mendukung refund lewat API.", true)
		}
		res, err = rf.Refund(ctx, provider.RefundRequest{ProviderRef: r.ProviderRef, RefundID: r.ID, Amount: r.Amount, Reason: "Refund kasir"})
	}
	if err != nil {
		if transientRefundError(err) {
			return retry("penyedia belum bisa memproses: "+err.Error(), backoff(refundBaseBackoff, r.Attempts+1))
		}
		return attention("Penyedia menolak refund: "+err.Error(), true)
	}
	switch res.Status {
	case provider.RefundSucceeded:
		return outcome{status: RefundSucceeded, refRef: res.ProviderRefundID, tried: 1}
	case provider.RefundFailed:
		// Piti: a failed refund's amount can be refunded again, but only with a new key (the old one replays this answer).
		why := "Penyedia menyatakan refund gagal; uangnya belum keluar."
		if r.Attempt >= refundMaxAttempts || expired {
			o := attention(why, true)
			o.refRef = res.ProviderRefundID
			return o
		}
		return outcome{status: RefundFailed, refRef: res.ProviderRefundID, err: why, tried: 1, definite: true, respawn: true,
			delay: backoff(refundPollBackoff, r.Attempt)}
	}
	return outcome{status: RefundPending, refRef: res.ProviderRefundID, tried: 1, delay: refundPollBackoff}
}

// RetryProviderRefund implements api.ProviderRefunds: the owner asks again for a refund that needs attention. After a
// definite answer the provider remembers the old key, so the ask is a new attempt row with a new key; when the outcome
// was never made definite (the provider could not be reached) the same row and key go again, so a refund that did go
// through is replayed, not paid twice.
func (s *IntentService) RetryProviderRefund(ctx context.Context, businessID, id uuid.UUID, by api.Actor) (api.ProviderRefund, error) {
	var out store.PaymentProviderRefund
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		r, err := q.GetProviderRefundForUpdate(ctx, store.GetProviderRefundForUpdateParams{BusinessID: businessID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrProviderRefundNotFound
		}
		if err != nil {
			return err
		}
		if r.Status != RefundNeedsAttention {
			return api.ErrProviderRefundState
		}
		now := s.opt.Now()
		if !r.Definite {
			if err := q.RequeueProviderRefund(ctx, store.RequeueProviderRefundParams{BusinessID: businessID, ID: id, Now: now}); err != nil {
				return err
			}
			out = r
			out.Status = RefundQueued
		} else {
			if err := q.SetProviderRefundRetried(ctx, store.SetProviderRefundRetriedParams{BusinessID: businessID, ID: id}); err != nil {
				return err
			}
			newID := providerRefundID(r.RefundID, r.IntentID, int(r.Attempt)+1)
			if _, err := q.InsertProviderRefund(ctx, store.InsertProviderRefundParams{ID: newID, BusinessID: businessID, RefundID: r.RefundID, IntentID: r.IntentID,
				ProviderCode: r.ProviderCode, ProviderRef: r.ProviderRef, Amount: r.Amount, Attempt: r.Attempt + 1, NextAttemptAt: now}); err != nil {
				return err
			}
			if out, err = q.GetProviderRefundForUpdate(ctx, store.GetProviderRefundForUpdateParams{BusinessID: businessID, ID: newID}); err != nil {
				return err
			}
		}
		raw, _ := json.Marshal(map[string]any{"refund_id": r.RefundID, "intent_id": r.IntentID, "attempt": out.Attempt, "same_key": !r.Definite})
		return q.InsertAuditLog(ctx, store.InsertAuditLogParams{BusinessID: businessID, ActorMembershipID: by.MembershipID, ActorUserID: by.UserID,
			Action: AuditProviderRefundRetry, TargetType: pgtype.Text{String: "payment_provider_refund", Valid: true}, TargetID: uuid.NullUUID{UUID: out.ID, Valid: true}, Data: raw})
	})
	if err != nil {
		return api.ProviderRefund{}, err
	}
	res := []api.ProviderRefund{toProviderRefund(out)}
	if err := s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		return s.fillOrders(ctx, store.New(tx), businessID, res)
	}); err != nil {
		return api.ProviderRefund{}, err
	}
	return res[0], nil
}

func toProviderRefund(r store.PaymentProviderRefund) api.ProviderRefund {
	return api.ProviderRefund{ID: r.ID, RefundID: r.RefundID, IntentID: r.IntentID, ProviderCode: r.ProviderCode, Amount: r.Amount, Status: r.Status,
		Attempt: int(r.Attempt), ProviderRefundRef: r.ProviderRefundRef.String, Attempts: int(r.Attempts), LastError: r.LastError.String,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

// ProviderRefunds implements api.ProviderRefunds: the owner's list of provider refunds, newest first, optionally
// only one status, and how many need the owner (for a badge).
func (s *IntentService) ProviderRefunds(ctx context.Context, businessID uuid.UUID, status string) (api.ProviderRefundList, error) {
	var out api.ProviderRefundList
	err := s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		rows, err := q.ListProviderRefunds(ctx, store.ListProviderRefundsParams{BusinessID: businessID, Status: status, MaxRows: 200})
		if err != nil {
			return err
		}
		for _, r := range rows {
			out.Data = append(out.Data, toProviderRefund(r))
		}
		if err := s.fillOrders(ctx, q, businessID, out.Data); err != nil {
			return err
		}
		n, err := q.CountProviderRefundsNeedingAttention(ctx, businessID)
		out.NeedsAttention = int(n)
		return err
	})
	return out, err
}

// fillOrders adds the order id and receipt number of each refund (one query for the whole list).
func (s *IntentService) fillOrders(ctx context.Context, q *store.Queries, businessID uuid.UUID, items []api.ProviderRefund) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.RefundID)
	}
	rows, err := q.ListRefundOrders(ctx, store.ListRefundOrdersParams{BusinessID: businessID, RefundIds: ids})
	if err != nil {
		return fmt.Errorf("refund orders: %w", err)
	}
	by := make(map[uuid.UUID]store.ListRefundOrdersRow, len(rows))
	for _, r := range rows {
		by[r.RefundID] = r
	}
	for i := range items {
		if r, ok := by[items[i].RefundID]; ok {
			items[i].OrderID, items[i].OrderNumber = r.OrderID, r.OrderNumber
		}
	}
	return nil
}

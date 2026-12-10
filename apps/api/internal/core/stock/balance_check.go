package stock

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/stock/store"
	"pos/api/internal/platform/tenant"
)

// The daily stock balance check (ADR-0008): stock_balances is a cache of the sum of
// stock_movements, so the two must agree. The check never repairs: a mismatch means a bug or a
// change outside the ledger, and an owner or engineer must look at it.
const (
	// BalanceCheckJob is the job name in platform/jobs.
	BalanceCheckJob = "stock.balance_check"
	// BalanceCheckEvery is how often the job runs.
	BalanceCheckEvery = 24 * time.Hour
	// AuditBalanceMismatch is the audit action written once per business and run with mismatches.
	AuditBalanceMismatch = "stock.balance_mismatch"
	// balanceCheckSample is how many mismatching pairs one audit entry lists.
	balanceCheckSample = 20
	// balanceCheckLimit bounds the pairs read per business and run.
	balanceCheckLimit = 1000
)

// BalanceMismatch is one (outlet, variant) whose balance is not the sum of its movements.
type BalanceMismatch struct {
	OutletID       uuid.UUID `json:"outlet_id"`
	VariantID      uuid.UUID `json:"variant_id"`
	OnHand         string    `json:"on_hand"`
	MovementsTotal string    `json:"movements_total"`
}

// BalanceCheckResult is what one run found.
type BalanceCheckResult struct {
	Businesses int
	// Mismatches per business, only businesses with at least one.
	Mismatches map[uuid.UUID][]BalanceMismatch
}

// BalanceChecker runs the check over every business.
type BalanceChecker struct {
	run *tenant.Runner
	log *slog.Logger
}

// NewBalanceChecker returns the checker; log may be nil (slog.Default).
func NewBalanceChecker(run *tenant.Runner, log *slog.Logger) *BalanceChecker {
	if log == nil {
		log = slog.Default()
	}
	return &BalanceChecker{run: run, log: log}
}

// Run checks every business. A business with mismatches gets one audit entry
// (AuditBalanceMismatch, with the count and up to balanceCheckSample pairs) and an error log line.
// One business failing does not stop the others; the failures are returned joined.
func (c *BalanceChecker) Run(ctx context.Context) (BalanceCheckResult, error) {
	res := BalanceCheckResult{Mismatches: map[uuid.UUID][]BalanceMismatch{}}
	var ids []uuid.UUID
	if err := c.run.ScanBusinessesTx(ctx, func(ctx context.Context, tx pgx.Tx) (err error) {
		ids, err = store.New(tx).ScanBusinessIDs(ctx)
		return err
	}); err != nil {
		return res, fmt.Errorf("list businesses: %w", err)
	}
	var errs []error
	for _, biz := range ids {
		if ctx.Err() != nil {
			errs = append(errs, ctx.Err())
			break
		}
		res.Businesses++
		found, err := c.checkBusiness(ctx, biz)
		if err != nil {
			errs = append(errs, fmt.Errorf("stock balance check %s: %w", biz, err))
			continue
		}
		if len(found) > 0 {
			res.Mismatches[biz] = found
			c.log.Error("stock balance mismatch", "business_id", biz, "pairs", len(found))
		}
	}
	return res, errors.Join(errs...)
}

func (c *BalanceChecker) checkBusiness(ctx context.Context, biz uuid.UUID) ([]BalanceMismatch, error) {
	var out []BalanceMismatch
	err := c.run.Tx(ctx, biz, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		rows, err := q.BalanceMismatches(ctx, store.BalanceMismatchesParams{BusinessID: biz, Lim: balanceCheckLimit})
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		for _, r := range rows {
			out = append(out, BalanceMismatch{OutletID: r.OutletID, VariantID: r.VariantID, OnHand: tidyQty(r.OnHand), MovementsTotal: tidyQty(r.MovementsTotal)})
		}
		sample := out
		if len(sample) > balanceCheckSample {
			sample = sample[:balanceCheckSample]
		}
		data, err := json.Marshal(map[string]any{"count": len(out), "truncated": len(rows) == balanceCheckLimit, "pairs": sample})
		if err != nil {
			return err
		}
		return q.InsertStockAudit(ctx, store.InsertStockAuditParams{
			BusinessID: biz, Action: AuditBalanceMismatch,
			TargetType: pgtype.Text{String: "stock_balance", Valid: true}, Data: data,
		})
	})
	return out, err
}

package loyalty

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/modules/loyalty/api"
	"pos/api/internal/modules/loyalty/store"
)

// Ledger kinds (loyalty_points_ledger.kind).
const (
	kindEarn          = "earn"
	kindRedeem        = "redeem"
	kindReverseEarn   = "reverse_earn"
	kindRestoreRedeem = "restore_redeem"
	kindAdjust        = "adjust"
)

// errInsufficient is returned by post when a redeem or a negative adjustment would take the balance
// below zero. The transaction must be rolled back (the ledger row was inserted before the check).
var errInsufficient = errors.New("loyalty: not enough points")

// posting is one append to the ledger and the matching change of the balance.
type posting struct {
	Customer uuid.UUID
	Kind     string
	Points   int64
	OrderID  uuid.NullUUID
	RefundID uuid.NullUUID
	Base     *int64
	Key      string // source_key: the idempotency key
	Note     *string
	By       uuid.NullUUID
	At       time.Time
	ID       uuid.UUID // optional (the mutation id of a redeem); a fresh UUIDv7 when nil
}

// balance is what a customer has after a posting.
type balance struct {
	Points   int64
	Lifetime int64
}

// post appends the row and moves the balance in the caller's transaction, and tells the devices
// (change_log entity loyalty_balance). A source_key that was written before changes nothing and
// returns applied=false, so every caller is idempotent. The customer row is locked through the
// balance row: postings of one customer are serial, so an overdraw check sees the others.
func post(ctx context.Context, q *store.Queries, businessID uuid.UUID, p posting) (applied bool, after balance, err error) {
	if p.Points == 0 || p.Points > api2Max || p.Points < -api2Max {
		return false, balance{}, fmt.Errorf("loyalty: posting of %d points", p.Points)
	}
	if err := q.EnsureBalance(ctx, store.EnsureBalanceParams{BusinessID: businessID, CustomerID: p.Customer}); err != nil {
		return false, balance{}, fmt.Errorf("ensure balance: %w", err)
	}
	cur, err := q.LockBalance(ctx, store.LockBalanceParams{BusinessID: businessID, CustomerID: p.Customer})
	if err != nil {
		return false, balance{}, fmt.Errorf("lock balance: %w", err)
	}
	id := p.ID
	if id == uuid.Nil {
		if id, err = uuid.NewV7(); err != nil {
			return false, balance{}, err
		}
	}
	at := p.At
	if at.IsZero() {
		at = time.Now().UTC()
	}
	n, err := q.InsertLedger(ctx, store.InsertLedgerParams{
		ID: id, BusinessID: businessID, CustomerID: p.Customer, Kind: p.Kind, Points: int32(p.Points),
		OrderID: p.OrderID, RefundID: p.RefundID, BaseAmount: int8Of(p.Base), SourceKey: p.Key,
		Note: textOf(p.Note), CreatedBy: p.By, CreatedAt: at,
	})
	if err != nil {
		return false, balance{}, fmt.Errorf("insert ledger %s: %w", p.Key, err)
	}
	if n == 0 {
		return false, balance{Points: cur.Points, Lifetime: cur.LifetimePoints}, nil
	}
	if p.Points < 0 && (p.Kind == kindRedeem || p.Kind == kindAdjust) && cur.Points+p.Points < 0 {
		return false, balance{Points: cur.Points, Lifetime: cur.LifetimePoints}, errInsufficient
	}
	var lifetime int64
	if p.Kind == kindEarn || p.Kind == kindReverseEarn {
		lifetime = p.Points
	}
	row, err := q.AddToBalance(ctx, store.AddToBalanceParams{BusinessID: businessID, CustomerID: p.Customer, Points: p.Points, Lifetime: lifetime})
	if err != nil {
		return false, balance{}, fmt.Errorf("add to balance: %w", err)
	}
	if err := q.InsertChangeLog(ctx, store.InsertChangeLogParams{
		BusinessID: businessID, Entity: api.EntityBalance, EntityID: p.Customer, Op: "upsert",
	}); err != nil {
		return false, balance{}, fmt.Errorf("change log: %w", err)
	}
	return true, balance{Points: row.Points, Lifetime: row.LifetimePoints}, nil
}

// api2Max bounds one posting (MaxPoints, as int64).
const api2Max = int64(MaxPoints)

func int8Of(v *int64) pgtype.Int8 {
	if v == nil {
		return pgtype.Int8{}
	}
	return pgtype.Int8{Int64: *v, Valid: true}
}

func textOf(v *string) pgtype.Text {
	if v == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *v, Valid: true}
}

// loadRules reads the settings of the business, or the defaults.
func loadRules(ctx context.Context, q *store.Queries, businessID uuid.UUID) (Rules, error) {
	s, err := q.GetSettings(ctx, businessID)
	if errors.Is(err, pgx.ErrNoRows) {
		return DefaultRules, nil
	}
	if err != nil {
		return Rules{}, fmt.Errorf("settings: %w", err)
	}
	return Rules{
		EarnAmount: s.EarnAmount, EarnPoints: int64(s.EarnPoints), RedeemValue: s.RedeemValue,
		RedeemMinPoints: int64(s.RedeemMinPoints), RedeemMaxBP: int64(s.RedeemMaxBp),
	}, nil
}

func loadTiers(ctx context.Context, q *store.Queries, businessID uuid.UUID) ([]Tier, error) {
	rows, err := q.ListTiers(ctx, businessID)
	if err != nil {
		return nil, fmt.Errorf("tiers: %w", err)
	}
	out := make([]Tier, 0, len(rows))
	for _, r := range rows {
		out = append(out, Tier{ID: r.ID.String(), Name: r.Name, MinPoints: r.MinPoints, MultiplierBP: int64(r.EarnMultiplierBp)})
	}
	return out, nil
}

func pgText(s string) pgtype.Text { return pgtype.Text{String: s, Valid: true} }

// loadPointRules reads the point rules that are on (PAR-12).
func loadPointRules(ctx context.Context, q *store.Queries, businessID uuid.UUID) ([]PointRule, error) {
	rows, err := q.ActivePointRules(ctx, businessID)
	if err != nil {
		return nil, fmt.Errorf("point rules: %w", err)
	}
	out := make([]PointRule, 0, len(rows))
	for _, r := range rows {
		pr := PointRule{Scope: r.Scope, Mode: r.Mode, Points: int64(r.Points)}
		if r.Amount.Valid {
			pr.Amount = r.Amount.Int64
		}
		if r.Scope == ruleProduct {
			pr.TargetID = nullID(r.ProductID)
		} else {
			pr.TargetID = nullID(r.CategoryID)
		}
		out = append(out, pr)
	}
	return out, nil
}

// loadEarnLines reads the active lines of an order for the point rules.
func loadEarnLines(ctx context.Context, q *store.Queries, businessID, orderID uuid.UUID) ([]EarnLine, error) {
	rows, err := q.OrderEarnLines(ctx, store.OrderEarnLinesParams{BusinessID: businessID, OrderID: orderID})
	if err != nil {
		return nil, fmt.Errorf("order lines: %w", err)
	}
	out := make([]EarnLine, 0, len(rows))
	for _, r := range rows {
		out = append(out, EarnLine{
			ProductID: r.ProductID.String(), CategoryID: nullID(r.CategoryID), QtyMilli: r.QtyMilli,
			Net: r.Net, Tax: r.TaxAlloc, Reward: r.IsReward,
		})
	}
	return out, nil
}

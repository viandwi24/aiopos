package loyalty

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	platform "pos/api/internal/core/platform/api"
	salesapi "pos/api/internal/core/sales/api"
	"pos/api/internal/modules/loyalty/api"
	"pos/api/internal/modules/loyalty/store"
	"pos/api/internal/platform/tenant"
)

// maxClockAhead is how far ahead of the server a sale may be stamped and still count as now.
const maxClockAhead = 10 * time.Minute

// verifier checks the discounts of a sale whose reason starts with "modul:promo:" or "modul:poin:"
// (sales/api.DiscountVerifier). The core gives such a discount the limit-and-approval exemption only
// when this says yes, so a forged reason on a modified device buys nothing: it is judged like any
// other discount. Every "no" is silent (false); the sale is stored either way.
type verifier struct {
	modules platform.Modules
}

// RegisterVerifiers installs the verifier of this module in the core's registry. Call once at startup.
func RegisterVerifiers(modules platform.Modules) {
	v := &verifier{modules: modules}
	salesapi.RegisterDiscountVerifier(api.ReasonPromoPrefix, v)
	salesapi.RegisterDiscountVerifier(api.ReasonRedeemPrefix, v)
	salesapi.RegisterDiscountVerifier(api.ReasonRewardPrefix, v)
}

func (v *verifier) VerifyDiscount(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, d salesapi.ModuleDiscount) (bool, error) {
	on, err := v.modules.ActiveKeys(tenant.WithBusiness(ctx, businessID), tx)
	if err != nil {
		return false, err
	}
	if !on[api.Key] {
		return false, nil
	}
	q := store.New(tx)
	switch {
	case strings.HasPrefix(d.Reason, api.ReasonPromoPrefix):
		return verifyPromo(ctx, q, businessID, d)
	case strings.HasPrefix(d.Reason, api.ReasonRedeemPrefix):
		return verifyRedeem(ctx, q, businessID, d)
	case strings.HasPrefix(d.Reason, api.ReasonRewardPrefix):
		return verifyReward(ctx, q, businessID, d)
	}
	return false, nil
}

// verifyPromo re-evaluates the promo on the server: it exists and is on, its schedule holds in the
// business time zone at the time of the sale, its conditions hold, and the discount is exactly what
// its reward gives (kind, value and amount, on the order or on a matching line).
func verifyPromo(ctx context.Context, q *store.Queries, businessID uuid.UUID, d salesapi.ModuleDiscount) (bool, error) {
	id, err := uuid.Parse(strings.TrimPrefix(d.Reason, api.ReasonPromoPrefix))
	if err != nil {
		return false, nil
	}
	row, err := q.GetPromo(ctx, store.GetPromoParams{BusinessID: businessID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if row.ArchivedAt != nil {
		return false, nil
	}
	zone, err := q.BusinessTimezone(ctx, businessID)
	if err != nil {
		return false, err
	}
	// The sale time is the device's clock. A sale stamped well ahead of the server's clock is not a sale of "now":
	// it could be moved into a happy hour that has not started. Offline sales are old, never ahead.
	if d.At.After(time.Now().Add(maxClockAhead)) {
		return false, nil
	}
	date, weekday, minute := localParts(d.At, zone)
	// A member is a customer of this business: a made-up customer_id does not make a members-only promo apply.
	member := false
	if d.CustomerID != uuid.Nil {
		if _, err := q.CustomerExists(ctx, store.CustomerExistsParams{BusinessID: businessID, ID: d.CustomerID}); err == nil {
			member = true
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return false, err
		}
	}
	cart := PromoCart{LocalDate: date, Weekday: weekday, Minute: minute, HasCustomer: member, Subtotal: d.OrderSubtotal}
	lineID := ""
	if d.Line != nil {
		var vp store.VariantProductRow
		if vp, err = q.VariantProduct(ctx, store.VariantProductParams{BusinessID: businessID, ID: d.Line.VariantID}); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return false, nil
			}
			return false, err
		}
		lineID = d.Line.ID.String()
		cart.Lines = []PromoCartLine{{ID: lineID, ProductID: vp.ProductID.String(), CategoryID: nullID(vp.CategoryID), Gross: d.Line.Gross}}
	}
	// A discount on a line needs an items promo, one on the order an order promo: the evaluator returns
	// discounts of the promo's own scope only, so a mismatch finds nothing below.
	for _, o := range EvaluatePromos([]PromoRule{ruleOf(row)}, cart) {
		for _, pd := range o.Discounts {
			if pd.Line == lineID && pd.Kind == d.Kind && pd.Value == d.Value && pd.Amount == d.Amount {
				return true, nil
			}
		}
	}
	return false, nil
}

// verifyRedeem takes the points of a redeemed-points discount in the sale's own transaction: the order
// has a customer, the points are within what the owner allows on this order and the customer has them,
// and the discount equals points x point value. The redemption is posted here (key redeem:<order>), so a
// discount never exists without its points; the later loyalty.redeem mutation finds it done.
func verifyRedeem(ctx context.Context, q *store.Queries, businessID uuid.UUID, d salesapi.ModuleDiscount) (bool, error) {
	raw := strings.TrimPrefix(d.Reason, api.ReasonRedeemPrefix)
	points, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || points < 1 || points > MaxPoints || strconv.FormatInt(points, 10) != raw {
		return false, nil
	}
	if d.Line != nil || d.CustomerID == uuid.Nil || d.Kind != "amount" {
		return false, nil
	}
	if _, err := q.CustomerExists(ctx, store.CustomerExistsParams{BusinessID: businessID, ID: d.CustomerID}); errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	rules, err := loadRules(ctx, q, businessID)
	if err != nil {
		return false, err
	}
	if d.Value != points*rules.RedeemValue || d.Amount != d.Value {
		return false, nil
	}
	// Serialise with every other posting of this customer, then check the balance before writing.
	if err := q.EnsureBalance(ctx, store.EnsureBalanceParams{BusinessID: businessID, CustomerID: d.CustomerID}); err != nil {
		return false, err
	}
	bal, err := q.LockBalance(ctx, store.LockBalanceParams{BusinessID: businessID, CustomerID: d.CustomerID})
	if err != nil {
		return false, err
	}
	if on, err := memberActive(ctx, q, businessID, d.CustomerID); err != nil || !on {
		return false, err
	}
	key := "redeem:" + d.OrderID.String()
	// Already taken (a retry, or the loyalty.redeem mutation came first): fine when it is these points.
	entries, err := q.LedgerOfOrder(ctx, store.LedgerOfOrderParams{BusinessID: businessID, OrderID: uuid.NullUUID{UUID: d.OrderID, Valid: true}})
	if err != nil {
		return false, err
	}
	for _, e := range entries {
		if e.SourceKey == key {
			return e.CustomerID == d.CustomerID && int64(e.Points) == -points, nil
		}
	}
	if points > RedeemCap(bal.Points, d.OrderSubtotal, rules) {
		return false, nil
	}
	if _, _, err := post(ctx, q, businessID, posting{
		Customer: d.CustomerID, Kind: kindRedeem, Points: -points,
		OrderID: uuid.NullUUID{UUID: d.OrderID, Valid: true}, Key: key,
		By: uuid.NullUUID{UUID: d.ActorID, Valid: true}, At: d.At,
	}); err != nil {
		return false, err
	}
	return true, nil
}

func ruleOf(r store.GetPromoRow) PromoRule {
	p := PromoRule{
		ID: r.ID.String(), Name: r.Name, Active: r.Active, DaysMask: int(r.DaysMask), MinSubtotal: r.MinSubtotal,
		MembersOnly: r.MembersOnly, Scope: r.Scope, CategoryID: nullID(r.CategoryID), ProductID: nullID(r.ProductID),
		RewardKind: r.RewardKind, RewardValue: r.RewardValue,
	}
	if r.StartsOn.Valid {
		p.StartsOn = r.StartsOn.Time.Format("2006-01-02")
	}
	if r.EndsOn.Valid {
		p.EndsOn = r.EndsOn.Time.Format("2006-01-02")
	}
	if r.StartMinute.Valid {
		v := int(r.StartMinute.Int16)
		p.StartMinute = &v
	}
	if r.EndMinute.Valid {
		v := int(r.EndMinute.Int16)
		p.EndMinute = &v
	}
	return p
}

func nullID(v uuid.NullUUID) string {
	if !v.Valid {
		return ""
	}
	return v.UUID.String()
}

// memberActive is false for a member the owner switched off.
func memberActive(ctx context.Context, q *store.Queries, businessID, customerID uuid.UUID) (bool, error) {
	b, err := q.GetBalance(ctx, store.GetBalanceParams{BusinessID: businessID, CustomerID: customerID})
	if errors.Is(err, pgx.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return b.Active, nil
}

// verifyReward takes the points of a reward item in the sale's own transaction (V3): the discount is a 100% line
// discount on exactly the variant of an active reward, the order has a known and active customer, the quantity is
// exactly one unit, and the customer holds the cost in points. The redemption is posted here (key reward:<line>), so a free
// reward line never exists without its points; a sale sent again finds it done. Stock leaves like for any sale.
func verifyReward(ctx context.Context, q *store.Queries, businessID uuid.UUID, d salesapi.ModuleDiscount) (bool, error) {
	id, err := uuid.Parse(strings.TrimPrefix(d.Reason, api.ReasonRewardPrefix))
	if err != nil || d.Line == nil || d.CustomerID == uuid.Nil || d.Kind != "percent" || d.Value != BP || d.Amount != d.Line.Gross {
		return false, nil
	}
	// A reward is one unit and always its own line: a line of more units (a paid item the reward was merged into)
	// is not a reward line, whatever the points would cover.
	if d.Line.QtyMilli != 1000 {
		return false, nil
	}
	rw, err := q.GetReward(ctx, store.GetRewardParams{BusinessID: businessID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !rw.Active || rw.ArchivedAt != nil || rw.VariantID != d.Line.VariantID {
		return false, nil
	}
	if _, err := q.CustomerExists(ctx, store.CustomerExistsParams{BusinessID: businessID, ID: d.CustomerID}); errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	cost := int64(rw.PointsCost)
	if cost < 1 || cost > MaxPoints {
		return false, nil
	}
	if err := q.EnsureBalance(ctx, store.EnsureBalanceParams{BusinessID: businessID, CustomerID: d.CustomerID}); err != nil {
		return false, err
	}
	bal, err := q.LockBalance(ctx, store.LockBalanceParams{BusinessID: businessID, CustomerID: d.CustomerID})
	if err != nil {
		return false, err
	}
	if on, err := memberActive(ctx, q, businessID, d.CustomerID); err != nil || !on {
		return false, err
	}
	key := "reward:" + d.Line.ID.String()
	entries, err := q.LedgerOfOrder(ctx, store.LedgerOfOrderParams{BusinessID: businessID, OrderID: uuid.NullUUID{UUID: d.OrderID, Valid: true}})
	if err != nil {
		return false, err
	}
	for _, e := range entries {
		if e.SourceKey == key {
			return e.CustomerID == d.CustomerID && int64(e.Points) == -cost, nil
		}
	}
	if bal.Points < cost {
		return false, nil
	}
	if _, _, err := post(ctx, q, businessID, posting{
		Customer: d.CustomerID, Kind: kindRedeem, Points: -cost,
		OrderID: uuid.NullUUID{UUID: d.OrderID, Valid: true}, Key: key,
		Note: ptr("Hadiah: " + rw.Name), By: uuid.NullUUID{UUID: d.ActorID, Valid: true}, At: d.At,
	}); err != nil {
		return false, err
	}
	return true, nil
}

func ptr[T any](v T) *T { return &v }

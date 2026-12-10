package commission

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/modules/commission/store"
	"pos/api/internal/platform/events"
)

// Core events this module reacts to (events.md section 3).
const (
	eventOrderPaid     = "order.paid"
	eventRefundCreated = "refund.created"
)

// handleLedger routes the two events of the module's one subscription. One subscription keeps the order
// per subscriber, so a refund never overtakes the sale it takes back.
func handleLedger(ctx context.Context, tx pgx.Tx, ev events.Event) error {
	switch ev.Type {
	case eventOrderPaid:
		return handlePaid(ctx, tx, ev)
	case eventRefundCreated:
		return handleRefund(ctx, tx, ev)
	}
	return fmt.Errorf("commission: unexpected event %s", ev.Type)
}

func saleKey(orderLine uuid.UUID) string    { return "sale:" + orderLine.String() }
func refundKey(refundLine uuid.UUID) string { return "refund:" + refundLine.String() }

// handlePaid writes one ledger row per sold line for the staff member who closed the order, at the
// rate of the group they were in on the local day of the sale. Idempotent twice over: the dispatcher
// commits it with the delivery row, and the ledger refuses a second "sale:<order_line_id>".
//
// A sale by someone who is in no group on that day earns nothing and is not written later when they
// are added: the report is about who was entitled at the time.
func handlePaid(ctx context.Context, tx pgx.Tx, ev events.Event) error {
	var p struct {
		OrderID uuid.UUID `json:"order_id"`
	}
	if err := json.Unmarshal(ev.Payload, &p); err != nil || p.OrderID == uuid.Nil {
		return fmt.Errorf("%s %s: payload tanpa order_id", ev.Type, ev.ID)
	}
	q := store.New(tx)
	o, err := q.OrderForCommission(ctx, store.OrderForCommissionParams{BusinessID: ev.BusinessID, ID: p.OrderID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // an order the server does not know: nobody to credit
	}
	if err != nil {
		return fmt.Errorf("order %s: %w", p.OrderID, err)
	}
	if o.Status == "voided" || o.Status == "open" {
		return nil
	}
	return creditOrder(ctx, q, ev.BusinessID, o, p.OrderID, ev.OccurredAt, nil)
}

// creditOrder writes the ledger rows of the active lines of a paid order (only those in `only` when it is not
// nil). Each line goes to the staff member named for it (commission_line_staff, the stylist of a service), else
// to the one who closed the order, at the rate of the group that staff member was in on the local day of the sale.
// A line whose staff member is in no group earns nothing. Idempotent: the ledger refuses a second
// "sale:<order_line_id>", so the paid event and the staff-per-line mutation may both run it, in either order.
func creditOrder(ctx context.Context, q *store.Queries, businessID uuid.UUID, o store.OrderForCommissionRow, orderID uuid.UUID, at time.Time, only map[uuid.UUID]bool) error {
	date, err := q.BusinessLocalDate(ctx, store.BusinessLocalDateParams{Instant: at, BusinessID: businessID})
	if err != nil {
		return fmt.Errorf("local date: %w", err)
	}
	assigned, err := q.LineStaffOfOrder(ctx, store.LineStaffOfOrderParams{BusinessID: businessID, OrderID: orderID})
	if err != nil {
		return fmt.Errorf("line staff of %s: %w", orderID, err)
	}
	staffOf := make(map[uuid.UUID]uuid.UUID, len(assigned))
	for _, a := range assigned {
		staffOf[a.OrderLineID] = a.MembershipID
	}
	rows, err := q.ActiveLinesForCommission(ctx, store.ActiveLinesForCommissionParams{BusinessID: businessID, OrderID: orderID})
	if err != nil {
		return fmt.Errorf("lines of %s: %w", orderID, err)
	}
	lines := make([]LineIn, len(rows))
	for i, r := range rows {
		lines[i] = LineIn{ID: r.ID, Net: r.Net, TaxExempt: r.TaxExempt}
	}
	bases := LineBases(lines, o.TaxInclusive, o.TaxTotal)
	type groupRates struct {
		rates Rates
		ok    bool
	}
	cache := map[uuid.UUID]groupRates{}
	ratesOf := func(staff uuid.UUID) (Rates, bool, error) {
		if c, ok := cache[staff]; ok {
			return c.rates, c.ok, nil
		}
		g, err := q.ActiveMembership(ctx, store.ActiveMembershipParams{BusinessID: businessID, MembershipID: staff, OnDate: date})
		if errors.Is(err, pgx.ErrNoRows) {
			cache[staff] = groupRates{}
			return Rates{}, false, nil
		}
		if err != nil {
			return Rates{}, false, fmt.Errorf("group of %s: %w", staff, err)
		}
		rates, err := loadRates(ctx, q, businessID, g.GroupID, g.RateBp)
		if err != nil {
			return Rates{}, false, err
		}
		cache[staff] = groupRates{rates, true}
		return rates, true, nil
	}
	for i, r := range rows {
		if only != nil && !only[r.ID] {
			continue
		}
		staff := o.StaffID
		if s, ok := staffOf[r.ID]; ok {
			staff = s
		}
		rates, ok, err := ratesOf(staff)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		rate := rates.Resolve(r.ProductID, r.CategoryID)
		amount := Commission(bases[i], rate)
		if amount == 0 {
			continue
		}
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		if _, err := q.InsertLedger(ctx, store.InsertLedgerParams{
			ID: id, BusinessID: businessID, OutletID: o.OutletID, MembershipID: staff, OrderID: orderID, OrderLineID: r.ID,
			BaseAmount: bases[i], RateBp: rate, Amount: amount, OccurredAt: at, SourceKey: saleKey(r.ID),
		}); err != nil {
			return fmt.Errorf("ledger %s: %w", r.ID, err)
		}
	}
	return nil
}

// handleRefund takes commission back for each refunded line, on the day of the refund, from the staff
// member and at the rate of the sale row of that line: the refund undoes what the sale earned, whatever
// the rules say today. A line with no sale row (nothing was earned) takes nothing back. The base is the
// refunded value of the line, without the tax inside the price (as the per-product report counts it), and
// the amount is rounded half up like a sale, then made negative.
func handleRefund(ctx context.Context, tx pgx.Tx, ev events.Event) error {
	var p struct {
		RefundID uuid.UUID `json:"refund_id"`
		OrderID  uuid.UUID `json:"order_id"`
	}
	if err := json.Unmarshal(ev.Payload, &p); err != nil || p.OrderID == uuid.Nil || p.RefundID == uuid.Nil {
		return fmt.Errorf("%s %s: payload tanpa refund_id atau order_id", ev.Type, ev.ID)
	}
	q := store.New(tx)
	o, err := q.OrderForCommission(ctx, store.OrderForCommissionParams{BusinessID: ev.BusinessID, ID: p.OrderID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("order %s: %w", p.OrderID, err)
	}
	lines, err := q.RefundLinesForCommission(ctx, store.RefundLinesForCommissionParams{BusinessID: ev.BusinessID, RefundID: p.RefundID})
	if err != nil {
		return fmt.Errorf("lines of refund %s: %w", p.RefundID, err)
	}
	for _, l := range lines {
		sale, err := creditRowOfLine(ctx, q, ev.BusinessID, l.OrderLineID)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return fmt.Errorf("sale row of %s: %w", l.OrderLineID, err)
		}
		base := l.Amount
		if o.TaxInclusive {
			base -= l.TaxAmount
		}
		amount := Commission(base, sale.RateBp)
		if amount == 0 {
			continue
		}
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		if _, err := q.InsertLedger(ctx, store.InsertLedgerParams{
			ID: id, BusinessID: ev.BusinessID, OutletID: o.OutletID, MembershipID: sale.MembershipID, OrderID: p.OrderID, OrderLineID: l.OrderLineID,
			RefundID: uuid.NullUUID{UUID: p.RefundID, Valid: true}, RefundLineID: uuid.NullUUID{UUID: l.ID, Valid: true},
			BaseAmount: -base, RateBp: sale.RateBp, Amount: -amount, OccurredAt: ev.OccurredAt, SourceKey: refundKey(l.ID),
		}); err != nil {
			return fmt.Errorf("ledger refund %s: %w", l.ID, err)
		}
	}
	return nil
}

// loadRates reads the rules of a group into a resolver.
func loadRates(ctx context.Context, q *store.Queries, businessID, groupID uuid.UUID, defaultBP int32) (Rates, error) {
	rules, err := q.RulesOfGroup(ctx, store.RulesOfGroupParams{BusinessID: businessID, GroupID: groupID})
	if err != nil {
		return Rates{}, fmt.Errorf("rules of %s: %w", groupID, err)
	}
	r := Rates{Default: defaultBP, Rules: make(map[RuleKey]int32, len(rules))}
	for _, rule := range rules {
		k := RuleKey{Scope: rule.Scope}
		if rule.TargetID.Valid {
			k.Target = rule.TargetID.UUID
		}
		r.Rules[k] = rule.RateBp
	}
	return r, nil
}

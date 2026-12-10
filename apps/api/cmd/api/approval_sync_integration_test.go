//go:build integration

package main

// Supervisor approval records (CORE-07, docs/specs/staff.md "Kontrak persetujuan") carried in the
// mutation envelope and checked by core/staff/api, through core/sync and cash.movement, over real
// Postgres. The older approved_by form is covered by cash_sync_integration_test.go.

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	platform "pos/api/internal/core/platform"
	"pos/api/internal/core/reports"
	staffapi "pos/api/internal/core/staff/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/tenant"
)

// payOut pushes a Rp20.000 pay-out of the cashier with the given approvals; made is created_at.
func (c *cashWorld) payOut(t *testing.T, shift, movement uuid.UUID, made time.Time, approvals ...syncapi.Approval) syncapi.Result {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"id": movement, "shift_id": shift, "kind": "pay_out", "amount": 20000,
		"category": "belanja", "note": "es batu", "created_at": made.UTC()})
	c.seq++
	m := syncapi.Mutation{ID: uuid.New(), DeviceSeq: c.seq, Type: "cash.movement", CreatedAt: made, ActorID: c.cashier,
		Approvals: approvals, Payload: raw}
	res, _, err := c.svc.Push(context.Background(), c.a.dev(), []syncapi.Mutation{m})
	if err != nil || len(res) != 1 {
		t.Fatalf("push: %v %v", res, err)
	}
	return res[0]
}

func target(id uuid.UUID) *uuid.UUID { return &id }

func TestApprovalRecordServesOneAction(t *testing.T) {
	c := newCashWorld(t)
	shift := c.open(t, c.cashier, 100000)
	now := time.Now().Add(-time.Minute)
	m1, m2, m3, m4 := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	withTarget := syncapi.Approval{ID: uuid.New(), Permission: "cash.pay_out", ApproverID: c.supervisor, ApprovedAt: now.Add(-5 * time.Second), TargetID: target(m1)}

	want(t, c.payOut(t, shift, m1, now, withTarget), syncapi.Applied, "")
	var approver, actor, tgt uuid.UUID
	var perm, typ string
	if err := c.d.Owner.QueryRow(context.Background(), `select approver_id, actor_id, permission, target_id, mutation_type from approvals where id = $1`, withTarget.ID).
		Scan(&approver, &actor, &perm, &tgt, &typ); err != nil {
		t.Fatal(err)
	}
	if approver != c.supervisor || actor != c.cashier || perm != "cash.pay_out" || tgt != m1 || typ != "cash.movement" {
		t.Fatalf("approval row %s %s %s %s %s", approver, actor, perm, tgt, typ)
	}
	if n := c.count(t, c.a.biz, `select count(*) from audit_log where action = 'approval.granted' and approved_by = $1 and target_id = $2`, c.supervisor, m1); n != 1 {
		t.Fatalf("approval audit entries: %d", n)
	}
	if n := c.count(t, c.a.biz, `select count(*) from cash_movements where id = $1 and approved_by = $2`, m1, c.supervisor); n != 1 {
		t.Fatalf("the movement does not name its approver: %d", n)
	}

	// The same approval for another movement: it names another target.
	want(t, c.payOut(t, shift, m2, now, withTarget), syncapi.Rejected, "approval_mismatch")
	// An approval without a target serves the first action only.
	loose := syncapi.Approval{ID: uuid.New(), Permission: "cash.pay_out", ApproverID: c.supervisor, ApprovedAt: now}
	want(t, c.payOut(t, shift, m3, now, loose), syncapi.Applied, "")
	want(t, c.payOut(t, shift, m4, now, loose), syncapi.Rejected, "approval_reused")
	// An approval of another right does not count.
	other := syncapi.Approval{ID: uuid.New(), Permission: "cash.drawer.open", ApproverID: c.supervisor, ApprovedAt: now}
	want(t, c.payOut(t, shift, m4, now, other), syncapi.Rejected, "approval_required")
	// The approver may not be the actor.
	self := syncapi.Approval{ID: uuid.New(), Permission: "cash.pay_out", ApproverID: c.cashier, ApprovedAt: now}
	want(t, c.payOut(t, shift, m4, now, self), syncapi.Rejected, "approver_invalid")
	if n := c.count(t, c.a.biz, `select count(*) from approvals`); n != 2 {
		t.Fatalf("approvals stored: %d, want 2", n)
	}
}

// The approver's rights count at approved_at (auth-and-roles.md section 5): held then and taken
// away since is accepted for review; taken away before the approval is refused.
func TestApprovalIsCheckedAtApprovedAt(t *testing.T) {
	c := newCashWorld(t)
	shift := c.open(t, c.cashier, 100000)
	before := time.Now().Add(-30 * time.Second)
	c.exec(t, c.a.biz, `update memberships set permissions_remove = '{cash.pay_out}' where id = $1`, c.supervisor)
	after := time.Now().Add(2 * time.Second)

	held := syncapi.Approval{ID: uuid.New(), Permission: "cash.pay_out", ApproverID: c.supervisor, ApprovedAt: before}
	want(t, c.payOut(t, shift, uuid.New(), after.Add(time.Second), held), syncapi.NeedsReview, "approver_changed")
	if n := c.count(t, c.a.biz, `select count(*) from approvals where review_code = 'approver_changed'`); n != 1 {
		t.Fatalf("flagged approvals: %d", n)
	}
	late := syncapi.Approval{ID: uuid.New(), Permission: "cash.pay_out", ApproverID: c.supervisor, ApprovedAt: after}
	want(t, c.payOut(t, shift, uuid.New(), after.Add(time.Second), late), syncapi.Rejected, "approver_invalid")
	// A member who did not exist when the approval was given is no approver either.
	newcomer := uuid.New()
	c.exec(t, c.a.biz, `insert into memberships (id, business_id, display_name, role, all_outlets, status) values ($1, $2, 'Baru', 'manager', true, 'active')`, newcomer, c.a.biz)
	c.exec(t, c.a.biz, `update memberships set status = 'disabled' where id = $1`, newcomer)
	early := syncapi.Approval{ID: uuid.New(), Permission: "cash.pay_out", ApproverID: newcomer, ApprovedAt: before}
	want(t, c.payOut(t, shift, uuid.New(), before.Add(time.Second), early), syncapi.Rejected, "approver_invalid")
}

// A discount above the cashier's limit needs an approver whose own limit covers it (CORE-07 rule 4,
// CORE-12): the supervisor at 20% does not approve 30%, the manager at 50% does.
func TestDiscountApprovalNeedsTheApproversLimit(t *testing.T) {
	c := newCashWorld(t)
	c.exec(t, c.a.biz, `update memberships set discount_limit_bp = 2000 where id = $1`, c.supervisor)
	c.exec(t, c.a.biz, `update memberships set discount_limit_bp = 5000 where id = $1`, c.manager)
	run := tenant.New(c.d.App)
	order := uuid.New()
	try := func(approver uuid.UUID) error {
		m := syncapi.Mutation{ID: uuid.New(), Type: "order.complete", CreatedAt: time.Now(), ActorID: c.cashier,
			Approvals: []syncapi.Approval{{ID: uuid.New(), Permission: "order.discount", ApproverID: approver, ApprovedAt: time.Now(), TargetID: &order}}}
		return run.Tx(context.Background(), c.a.biz, func(ctx context.Context, tx pgx.Tx) error {
			dec, err := staffapi.Require(ctx, tx, c.a.dev(), m, staffapi.Action{
				Permission: auth.OrderDiscount, TargetType: "order", TargetID: order, MinDiscountBP: 3000})
			if err == nil && dec.ApprovedBy.UUID != approver {
				t.Errorf("approved by %v, want %s", dec.ApprovedBy, approver)
			}
			return err
		})
	}
	if err := try(c.supervisor); err == nil || !hasCode(err, staffapi.RejectApproverInvalid) {
		t.Fatalf("a supervisor at 20%% approved 30%%: %v", err)
	}
	if err := try(c.manager); err != nil {
		t.Fatalf("the manager at 50%%: %v", err)
	}
}

func hasCode(err error, code string) bool {
	type coder interface{ Code() string }
	var c coder
	for e := err; e != nil; {
		if x, ok := e.(coder); ok {
			c = x
			break
		}
		u, ok := e.(interface{ Unwrap() error })
		if !ok {
			break
		}
		e = u.Unwrap()
	}
	return c != nil && c.Code() == code
}

// The owner's shift detail sums the same expected cash the server stored at close: the formula in
// queries/reports/shifts.sql equals the one in queries/cash/cash.sql.
func TestShiftDetailMatchesTheClose(t *testing.T) {
	c := newCashWorld(t)
	shift := c.open(t, c.cashier, 100000)
	c.sell(t, shift)
	want(t, c.movement(t, c.cashier, uuid.Nil, shift, "pay_in", 10000, "receh", ""), syncapi.Applied, "")
	want(t, c.movement(t, c.manager, uuid.Nil, shift, "pay_out", 5000, "belanja", ""), syncapi.Applied, "")
	res := c.closeShift(t, c.manager, shift, 150000, "")
	d, err := reports.New(tenant.New(c.d.App), platform.Business{}).GetShift(context.Background(), c.a.biz, shift)
	if err != nil {
		t.Fatal(err)
	}
	if d.ExpectedCash == nil || res.Answer["expected_cash"] != *d.ExpectedCash || d.Breakdown.Expected() != *d.ExpectedCash {
		t.Fatalf("close answered %v, detail stored %v, breakdown sums %d", res.Answer["expected_cash"], d.ExpectedCash, d.Breakdown.Expected())
	}
	if d.Breakdown.PayIn != 10000 || d.Breakdown.PayOut != 5000 || d.Breakdown.CashSales == 0 || d.OrderCount != 1 {
		t.Fatalf("detail %+v", d)
	}
}

// One approval without id and without target serves one action only, also inside one mutation: the
// derived id comes from the approval, not from the action it is used for (CORE-07 rule 2).
func TestIdlessLooseApprovalServesOneActionInAMutation(t *testing.T) {
	c := newCashWorld(t)
	c.exec(t, c.a.biz, `update memberships set discount_limit_bp = 5000 where id = $1`, c.manager)
	run := tenant.New(c.d.App)
	first, second := uuid.New(), uuid.New()
	m := syncapi.Mutation{ID: uuid.New(), Type: "order.complete", CreatedAt: time.Now(), ActorID: c.cashier,
		Approvals: []syncapi.Approval{{Permission: "order.discount", ApproverID: c.manager, ApprovedAt: time.Now()}}}
	err := run.Tx(context.Background(), c.a.biz, func(ctx context.Context, tx pgx.Tx) error {
		act := staffapi.Action{Permission: auth.OrderDiscount, TargetType: "order_discount", TargetID: first, MinDiscountBP: 3000}
		if _, err := staffapi.Require(ctx, tx, c.a.dev(), m, act); err != nil {
			t.Fatalf("first action: %v", err)
		}
		// The same action again (a resent mutation) is still accepted.
		if _, err := staffapi.Require(ctx, tx, c.a.dev(), m, act); err != nil {
			t.Fatalf("same action again: %v", err)
		}
		act.TargetID = second
		_, err := staffapi.Require(ctx, tx, c.a.dev(), m, act)
		return err
	})
	if !hasCode(err, staffapi.RejectApprovalReused) {
		t.Fatalf("one id-less approval served two discounts: %v", err)
	}
}

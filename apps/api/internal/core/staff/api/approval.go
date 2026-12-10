package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/staff/store"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
)

// Supervisor approval (CORE-07, docs/specs/staff.md "Kontrak persetujuan"). A domain that applies a
// mutation calls Authorize (or Require) for each action that needs a right; this file checks the
// approval the device sent, records it once in table approvals with an audit entry, and says who
// approved. It never decides what needs a right: that is the caller's rule.

// Codes of a rejected mutation (unprocessable). Never rename one: devices match on them.
const (
	// RejectApprovalRequired: the actor lacks the right and the mutation carries no approval for it.
	RejectApprovalRequired = "approval_required"
	// RejectApproverInvalid: the approver is no member, is the actor, or did not hold the right (or
	// the discount limit) when they approved.
	RejectApproverInvalid = "approver_invalid"
	// RejectApprovalMismatch: the approval names another target than the action it is used for.
	RejectApprovalMismatch = "approval_mismatch"
	// RejectApprovalReused: the approval id was already used for another action.
	RejectApprovalReused = "approval_reused"
)

// ReviewApproverChanged is the needs_review code of a mutation whose approver held the right when
// they approved but no longer does (auth-and-roles.md section 5): stored, and shown to the owner.
const ReviewApproverChanged = "approver_changed"

// Action is one thing a mutation does that needs a right.
type Action struct {
	Permission auth.Permission
	// TargetType names what is acted on, for the audit trail: cash_movement, order, order_line,
	// order_discount, refund, receivable, ...
	TargetType string
	// TargetID is the id of that thing; uuid.Nil when there is none.
	TargetID uuid.UUID
	// MinDiscountBP: for a discount above the actor's limit (CORE-12), the approver's own
	// discount_limit_bp must be at least this. 0 for every other action.
	MinDiscountBP int32
}

// Decision is the outcome of an approval that was accepted.
type Decision struct {
	// ApprovedBy is the approver, to store in the domain row (approved_by, void_approved_by). Not
	// valid when the actor needed no approval.
	ApprovedBy uuid.NullUUID
	// ApprovalID is the approval row written (or found again), uuid.Nil without approval.
	ApprovalID uuid.UUID
	// Review is ReviewApproverChanged when the approver has lost the right since; the caller flags
	// its verdict with it. Empty otherwise.
	Review string
}

// Authorize lets the actor do act when actor (their effective rights) holds the permission, and
// otherwise asks Require for a supervisor approval. Use it for rights such as cash.pay_out,
// order.void, order.refund, order.line.void.
func Authorize(ctx context.Context, tx pgx.Tx, d syncapi.Device, m syncapi.Mutation, actor auth.PermissionSet, act Action) (Decision, error) {
	if actor.Has(act.Permission) && act.MinDiscountBP == 0 {
		return Decision{}, nil
	}
	return Require(ctx, tx, d, m, act)
}

// Require demands an approval for act from the mutation, whatever the actor may do. Use it when the
// caller already knows the actor is not enough (a discount above the actor's limit).
//
// The approval is the entry of m.Approvals for act.Permission (with act.TargetID, or without a
// target), or else the older m.ApprovedBy. It is refused when there is none (approval_required),
// when the approver is the actor or did not hold the right at approved_at (approver_invalid), when
// it names another target (approval_mismatch), or when its id served another action before
// (approval_reused). An approver who held the right then and not now is accepted with Review set.
//
// Every refusal is an unprocessable *apperr.Error: returned from a sync handler, the mutation is
// rejected and nothing it wrote stays.
func Require(ctx context.Context, tx pgx.Tx, d syncapi.Device, m syncapi.Mutation, act Action) (Decision, error) {
	if !act.Permission.Known() {
		return Decision{}, fmt.Errorf("approval for unknown permission %q", act.Permission)
	}
	q := store.New(tx)
	rec, err := pick(ctx, q, d, m, act)
	if err != nil {
		return Decision{}, err
	}
	bad := func(why string) error {
		return apperr.New(apperr.KindUnprocessable, RejectApproverInvalid, "Persetujuan tidak sah").
			WithDetail("Penyetuju %s %s (izin %s).", rec.ApproverID, why, act.Permission)
	}
	if rec.ApproverID == uuid.Nil {
		return Decision{}, bad("kosong")
	}
	if rec.ApproverID == m.ActorID {
		return Decision{}, bad("sama dengan pelaku")
	}
	at := rec.ApprovedAt
	if at.IsZero() || (!m.CreatedAt.IsZero() && at.After(m.CreatedAt)) {
		at = m.CreatedAt // an approval cannot come after the action it allowed
	}

	review, err := held(ctx, q, d, rec.ApproverID, at, act)
	if err != nil {
		return Decision{}, err
	}
	if review == refused {
		return Decision{}, bad("tidak memegang izin itu saat menyetujui")
	}

	id := rec.ID
	if id == uuid.Nil {
		id = uuid.NewSHA1(m.ID, []byte(string(act.Permission)+"/"+act.TargetID.String()))
	}
	code := ""
	if review == changed {
		code = ReviewApproverChanged
	}
	target := uuid.NullUUID{UUID: act.TargetID, Valid: act.TargetID != uuid.Nil}
	n, err := q.InsertApproval(ctx, store.InsertApprovalParams{
		ID: id, BusinessID: d.BusinessID, OutletID: d.OutletID, DeviceID: d.ID, Permission: string(act.Permission),
		TargetType: act.TargetType, TargetID: target, ActorID: m.ActorID, ApproverID: rec.ApproverID,
		ApprovedAt: at, MutationID: m.ID, MutationType: m.Type, ReviewCode: text(code),
	})
	if err != nil {
		return Decision{}, fmt.Errorf("record approval %s: %w", id, err)
	}
	if n == 0 {
		// Seen before: fine when it is the same action (a resent action), refused otherwise.
		prev, err := q.GetApproval(ctx, store.GetApprovalParams{BusinessID: d.BusinessID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			// The id is taken in another business, which this one cannot see.
			return Decision{}, reused(id)
		}
		if err != nil {
			return Decision{}, err
		}
		if prev.Permission != string(act.Permission) || prev.TargetType != act.TargetType || prev.TargetID != target ||
			prev.ApproverID != rec.ApproverID || prev.ActorID != m.ActorID {
			return Decision{}, reused(id)
		}
	} else {
		data, _ := json.Marshal(map[string]any{
			"approval_id": id, "permission": act.Permission, "mutation_id": m.ID, "mutation_type": m.Type,
			"approved_at": at.UTC(), "review": code,
		})
		if err := q.InsertApprovalAudit(ctx, store.InsertApprovalAuditParams{
			BusinessID: d.BusinessID, ActorMembershipID: uuid.NullUUID{UUID: m.ActorID, Valid: true},
			ApprovedBy: uuid.NullUUID{UUID: rec.ApproverID, Valid: true}, DeviceID: uuid.NullUUID{UUID: d.ID, Valid: true},
			TargetType: text(act.TargetType), TargetID: target, Data: data,
		}); err != nil {
			return Decision{}, err
		}
	}
	return Decision{ApprovedBy: uuid.NullUUID{UUID: rec.ApproverID, Valid: true}, ApprovalID: id, Review: code}, nil
}

func reused(id uuid.UUID) error {
	return apperr.New(apperr.KindUnprocessable, RejectApprovalReused, "Persetujuan sudah dipakai").
		WithDetail("Persetujuan %s sudah dipakai untuk aksi lain; satu persetujuan untuk satu aksi.", id)
}

// pick finds the approval of the mutation for act: an entry for the permission and this target
// first, then one without a target, then the older approved_by.
func pick(ctx context.Context, q *store.Queries, d syncapi.Device, m syncapi.Mutation, act Action) (syncapi.Approval, error) {
	var loose []syncapi.Approval
	other := false
	for i, a := range m.Approvals {
		if a.Permission != string(act.Permission) {
			continue
		}
		switch {
		case a.TargetID == nil || *a.TargetID == uuid.Nil:
			if a.ID == uuid.Nil {
				// The id comes from the approval (its place in the envelope), never from the action it
				// is used for: otherwise one id-less approval without a target would serve every
				// action of its permission in the mutation, each under a fresh derived id.
				a.ID = uuid.NewSHA1(m.ID, []byte(fmt.Sprintf("approvals/%d/%s", i, a.Permission)))
			}
			loose = append(loose, a)
		case act.TargetID != uuid.Nil && *a.TargetID == act.TargetID:
			return a, nil
		default:
			other = true
		}
	}
	// An approval without a target serves the first action that has not used it yet.
	for _, a := range loose {
		prev, err := q.GetApproval(ctx, store.GetApprovalParams{BusinessID: d.BusinessID, ID: a.ID})
		if errors.Is(err, pgx.ErrNoRows) {
			return a, nil
		}
		if err != nil {
			return syncapi.Approval{}, err
		}
		if prev.Permission == string(act.Permission) && prev.TargetID == (uuid.NullUUID{UUID: act.TargetID, Valid: act.TargetID != uuid.Nil}) {
			return a, nil // the same action, resent
		}
	}
	if len(loose) > 0 {
		return syncapi.Approval{}, reused(loose[0].ID)
	}
	if other {
		return syncapi.Approval{}, apperr.New(apperr.KindUnprocessable, RejectApprovalMismatch, "Persetujuan untuk aksi lain").
			WithDetail("Persetujuan %s di mutasi ini untuk target lain, bukan %s.", act.Permission, act.TargetID)
	}
	if len(m.Approvals) == 0 && m.ApprovedBy != nil && *m.ApprovedBy != uuid.Nil {
		return syncapi.Approval{Permission: string(act.Permission), ApproverID: *m.ApprovedBy, ApprovedAt: m.CreatedAt}, nil
	}
	return syncapi.Approval{}, apperr.New(apperr.KindUnprocessable, RejectApprovalRequired, "Perlu persetujuan supervisor").
		WithDetail("Aksi ini butuh izin %s; pelaku tidak punya dan tidak ada persetujuan.", act.Permission)
}

type standing int

const (
	refused standing = iota // did not hold the right when approving
	holds                   // holds it now
	changed                 // held it when approving, not any more
)

// held tells whether the approver held act's right (active, allowed at the outlet, the permission,
// the discount limit) at the moment at, and whether they still do.
func held(ctx context.Context, q *store.Queries, d syncapi.Device, approver uuid.UUID, at time.Time, act Action) (standing, error) {
	now, err := q.ApproverNow(ctx, store.ApproverNowParams{BusinessID: d.BusinessID, ID: approver, OutletID: d.OutletID})
	if errors.Is(err, pgx.ErrNoRows) {
		return refused, nil
	}
	if err != nil {
		return refused, err
	}
	if grants(now.Status, now.Role, now.PermissionsAdd, now.PermissionsRemove, now.DiscountLimitBp, now.OutletOk.Valid && now.OutletOk.Bool, act) {
		return holds, nil
	}
	then, err := q.RightsAt(ctx, store.RightsAtParams{BusinessID: d.BusinessID, MembershipID: approver, At: at, OutletID: d.OutletID})
	switch {
	case err == nil:
		if grants(then.Status, then.Role, then.PermissionsAdd, then.PermissionsRemove, then.DiscountLimitBp, then.OutletOk, act) {
			return changed, nil
		}
		return refused, nil
	case !errors.Is(err, pgx.ErrNoRows):
		return refused, err
	}
	// No snapshot that old: the member did not exist yet, or is older than the history (0014).
	if now.CreatedAt.After(at) {
		return refused, nil
	}
	since, err := q.StaffChangedSince(ctx, store.StaffChangedSinceParams{BusinessID: d.BusinessID, ID: uuid.NullUUID{UUID: approver, Valid: true}, Since: at})
	if err != nil {
		return refused, err
	}
	if since {
		return changed, nil
	}
	return refused, nil
}

func grants(status, role string, add, remove []string, limit int32, outletOK bool, act Action) bool {
	return status == "active" && outletOK &&
		auth.Effective(auth.Role(role), add, remove).Has(act.Permission) && limit >= act.MinDiscountBP
}

func text(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }

package sales

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/sales/api"
	"pos/api/internal/core/sales/money"
	"pos/api/internal/core/sales/store"
	staffapi "pos/api/internal/core/staff/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
)

// DiscountTarget is the target_type of a discount approval (table approvals).
const DiscountTarget = "order_discount"

// approvalRefusals are the codes core/staff/api answers for an approval that does not stand. For a
// discount they become a review flag: the customer already paid the discounted price.
var approvalRefusals = map[string]bool{
	staffapi.RejectApprovalRequired: true,
	staffapi.RejectApproverInvalid:  true,
	staffapi.RejectApprovalMismatch: true,
	staffapi.RejectApprovalReused:   true,
}

// checkDiscounts judges every discount of the sale against the limit of who gave it (CORE-12 rule 3)
// and returns the order_discounts rows to store, with the amounts the server computed.
//
//   - The giver is the discount's created_by when that is a member of the business, else the
//     order's creator. Their memberships.discount_limit_bp is the limit.
//   - Within the limit (money.DiscountWithinLimit, base = line gross or order subtotal): stored.
//   - Above it: the mutation must carry an approval for order.discount with this discount's id as
//     target (or none), from someone whose own limit covers money.DiscountBP (staffapi.Require).
//     No valid approval flags discount_unapproved; no reason flags discount_no_reason. The sale is
//     stored either way.
func checkDiscounts(ctx context.Context, tx pgx.Tx, d syncapi.Device, m syncapi.Mutation, p *payload,
	res money.OrderResult, actorLimit int32, creator uuid.UUID, flag func(string)) ([]store.InsertOrderDiscountParams, error) {
	if p.Discounts == nil || len(*p.Discounts) == 0 {
		return nil, nil
	}
	q := store.New(tx)
	limits := map[uuid.UUID]int32{m.ActorID: actorLimit}
	limitOf := func(id uuid.UUID) (int32, bool, error) {
		if l, ok := limits[id]; ok {
			return l, true, nil
		}
		mem, err := q.GetMember(ctx, store.GetMemberParams{BusinessID: d.BusinessID, ID: id, OutletID: d.OutletID})
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, false, nil
		}
		if err != nil {
			return 0, false, err
		}
		limits[id] = mem.DiscountLimitBp
		return mem.DiscountLimitBp, true, nil
	}
	creatorLimit, _, err := limitOf(creator)
	if err != nil {
		return nil, err
	}

	rows := make([]store.InsertOrderDiscountParams, 0, len(*p.Discounts))
	for _, disc := range *p.Discounts {
		giver, limit := creator, creatorLimit
		if disc.CreatedBy != nil && *disc.CreatedBy != uuid.Nil {
			l, ok, err := limitOf(*disc.CreatedBy)
			if err != nil {
				return nil, err
			}
			if ok {
				giver, limit = *disc.CreatedBy, l
			} else {
				flag(api.ReviewCreatorUnknown)
			}
		}

		var base, amount int64
		var line uuid.NullUUID
		if disc.line >= 0 {
			base, amount = res.Lines[disc.line].Gross, res.Lines[disc.line].LineDiscount
			line = nullUUID(p.Lines[disc.line].ID)
		} else {
			base, amount = res.Subtotal, res.OrderDiscount
		}
		md := money.Discount{Kind: disc.Kind, Value: disc.Value}

		row := store.InsertOrderDiscountParams{
			ID: disc.ID, BusinessID: d.BusinessID, OrderID: p.Order.ID, OrderLineID: line,
			Kind: disc.Kind, Value: disc.Value, Amount: amount, Reason: text(disc.Reason),
			CreatedBy: giver, CreatedAt: disc.CreatedAt,
		}
		verified, err := verifyModuleDiscount(ctx, tx, d, m, p, res, disc, amount, base)
		if err != nil {
			return nil, err
		}
		if !money.DiscountWithinLimit(md, base, int64(limit)) && !verified {
			if disc.Reason == nil || *disc.Reason == "" {
				flag(api.ReviewDiscountNoReason)
			}
			dec, err := staffapi.Require(ctx, tx, d, m, staffapi.Action{
				Permission: auth.OrderDiscount, TargetType: DiscountTarget, TargetID: disc.ID,
				MinDiscountBP: int32(min(money.DiscountBP(md, base), 10000)),
			})
			var ae *apperr.Error
			switch {
			case err == nil:
				row.ApprovedBy = dec.ApprovedBy
				row.ApprovalID = nullUUID(dec.ApprovalID)
				if dec.Review != "" {
					flag(api.ReviewApproverChanged)
				}
			case errors.As(err, &ae) && approvalRefusals[ae.Code()]:
				flag(api.ReviewDiscountUnapproved)
			default:
				return nil, err
			}
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// verifyModuleDiscount asks the module that owns a "modul:" reason whether the discount is what its rules
// give (api.DiscountVerifier). No reason, no module registered for it, or a module that says no: false, and
// the discount is judged like any other (limit and approval). The module being off is the module's no.
func verifyModuleDiscount(ctx context.Context, tx pgx.Tx, d syncapi.Device, m syncapi.Mutation, p *payload,
	res money.OrderResult, disc discountIn, amount, base int64) (bool, error) {
	if disc.Reason == nil {
		return false, nil
	}
	v, ok := api.VerifierFor(*disc.Reason)
	if !ok {
		return false, nil
	}
	md := api.ModuleDiscount{
		ID: disc.ID, OrderID: p.Order.ID, Reason: *disc.Reason, Kind: disc.Kind, Value: disc.Value,
		Amount: amount, Base: base, OrderSubtotal: res.Subtotal, ActorID: m.ActorID, At: p.Order.CreatedAt,
	}
	if p.Order.ClosedAt != nil && !p.Order.ClosedAt.IsZero() {
		md.At = *p.Order.ClosedAt
	}
	if p.Order.CustomerID != nil {
		md.CustomerID = *p.Order.CustomerID
	}
	if disc.line >= 0 {
		md.Line = &api.ModuleDiscountLine{ID: p.Lines[disc.line].ID, VariantID: p.Lines[disc.line].VariantID, Gross: res.Lines[disc.line].Gross, QtyMilli: p.Lines[disc.line].qtyMilli}
	}
	return v.VerifyDiscount(ctx, tx, d.BusinessID, md)
}

func int8Ptr(v *int64) pgtype.Int8 {
	if v == nil {
		return pgtype.Int8{}
	}
	return pgtype.Int8{Int64: *v, Valid: true}
}

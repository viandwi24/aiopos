package sales

import (
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	customersapi "pos/api/internal/core/customers/api"
	"pos/api/internal/core/sales/api"
	"pos/api/internal/core/sales/money"
)

func text(s *string) pgtype.Text {
	if s == nil || *s == "" {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *s, Valid: true}
}

func nullUUIDPtr(id *uuid.UUID) uuid.NullUUID {
	if id == nil {
		return uuid.NullUUID{}
	}
	return nullUUID(*id)
}

// nullIfZero is the id for an event payload: JSON null when there is none.
func nullIfZero(id uuid.NullUUID) any {
	if !id.Valid {
		return nil
	}
	return id.UUID
}

// payloadCustomer is the customer id of a payload for an event: JSON null when there is none.
func payloadCustomer(id *uuid.UUID) any {
	if id == nil || *id == uuid.Nil {
		return nil
	}
	return *id
}

// reviewOrder is the priority of the codes: money first, then who, then the rest.
var reviewOrder = []string{
	api.ReviewTotalMismatch, api.ReviewPaymentShort, api.ReviewPaymentOver, api.ReviewActorDisabled,
	api.ReviewActorOutlet, api.ReviewActorPermission, api.ReviewDiscountUnapproved, api.ReviewDiscountNoReason,
	api.ReviewApproverChanged, api.ReviewDiscountUnverified, api.ReviewFeeFlagMismatch, api.ReviewMethodDisabled, api.ReviewCreatorUnknown,
	api.ReviewNumberConflict, api.ReviewNumberForeign, api.ReviewCashInconsistent,
	customersapi.ReviewOverLimit, customersapi.ReviewCustomerUnknown,
}

func sortReview(codes []string) []string {
	slices.SortStableFunc(codes, func(a, b string) int { return slices.Index(reviewOrder, a) - slices.Index(reviewOrder, b) })
	return codes
}

// recompute is the server's own total of the sale. The order's copied rates are used, not the
// current settings (CORE-13 rule 6). With a discounts list (CORE-12) each discount is applied as
// the device made it (percent or amount) by core/sales/money. Without one (an app from before
// CORE-12) the amounts on the lines are taken as claimed and the second result is true: the sale
// is flagged discount_unverified because nothing can be checked.
func recompute(p *payload, serviceTypes []string) (money.OrderResult, bool) {
	o := &p.Order
	in := money.OrderInput{
		ServiceChargeBP: o.ServiceChargeBP, TaxIncludesService: o.TaxIncludesService,
		TaxRateBP: o.TaxRateBP, TaxInclusive: o.TaxInclusive,
		RoundingMode: o.RoundingMode, RoundingUnit: o.RoundingUnit, RoundingAdjust: o.roundingAdjust,
		Lines: make([]money.LineInput, len(p.Lines)),
	}
	if o.OrderType != nil {
		in.ServiceApplies = money.ServiceApplies(*o.OrderType, serviceTypes)
	}
	charges{Taxes: o.Taxes, Fees: o.Fees}.apply(&in, o.OrderType)
	for i, l := range p.Lines {
		in.Lines[i] = money.LineInput{UnitPrice: l.UnitPrice, ModifiersTotal: l.ModifiersTotal, QtyMilli: l.qtyMilli, TaxExempt: l.TaxExempt, FeeFlag: l.FeeFlag}
	}
	if p.Discounts != nil {
		for _, d := range *p.Discounts {
			md := &money.Discount{Kind: d.Kind, Value: d.Value}
			if d.line >= 0 {
				in.Lines[d.line].Discount = md
			} else {
				in.OrderDiscount = md
			}
		}
		return money.Compute(in), false
	}
	var orderDiscount int64
	discounted := false
	for i, l := range p.Lines {
		if l.LineDiscount > 0 {
			in.Lines[i].Discount = &money.Discount{Kind: "amount", Value: l.LineDiscount}
			discounted = true
		}
		orderDiscount += l.OrderDiscountAlloc
	}
	if orderDiscount > 0 {
		in.OrderDiscount = &money.Discount{Kind: "amount", Value: orderDiscount}
		discounted = true
	}
	return money.Compute(in), discounted
}

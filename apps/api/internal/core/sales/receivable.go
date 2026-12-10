package sales

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	customersapi "pos/api/internal/core/customers/api"
	"pos/api/internal/core/sales/store"
	staffapi "pos/api/internal/core/staff/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
)

// Kasbon in order.complete (CORE-20, docs/specs/customers.md and sales.md). A sale may carry one
// payment of a method of kind receivable: the order is paid from the sales side and the amount
// becomes a receivable of the customer of the sale, with the due date of that payment. The kasbon
// id is the id of that payment. The customers domain owns the receivables table
// (customers/api.OpenReceivable); the rules of who may give it are here.

const kindReceivable = "receivable"

// kasbon is the receivable of a sale, checked and ready to store once the order exists.
type kasbon struct {
	pay        paymentIn
	customer   uuid.UUID
	due        time.Time
	approvedBy uuid.NullUUID
	overLimit  bool
}

func rejectKasbon(code, title, format string, args ...any) error {
	return apperr.New(apperr.KindUnprocessable, code, title).WithDetail(format, args...)
}

// prepareKasbon checks the customer of the sale and its kasbon payment, if any, before anything is
// written. It returns the customer to link to the order (invalid when none or unknown) and the
// kasbon to open (nil without one).
//
//   - A customer the server does not have: with kasbon the sale is rejected (unknown_customer);
//     without, it is stored without the link and flagged customer_unknown.
//   - Kasbon needs order.customer_id (customer_required), a due_date (due_date_required) and is at
//     most one per sale (receivable_multiple). It is refused for an archived customer
//     (customer_archived) and when it is larger than the order total, the server's recomputed total
//     (receivable_over_total): a debt for more than was sold is never money that was taken.
//   - With kasbon the customer row is locked (CreditOf) so concurrent sales see each other's kasbon.
//   - The actor needs receivable.create, else flagged actor_permission (the goods already left).
//   - Above the customer's limit (what they owe now plus this kasbon): the actor's own
//     receivable.over_limit, or an approval for it in the mutation (target_id = the kasbon id).
//     Without a valid one the kasbon is stored with over_limit and flagged receivable_over_limit.
func prepareKasbon(ctx context.Context, tx pgx.Tx, d syncapi.Device, m syncapi.Mutation, p *payload, total int64,
	methods map[string]store.ListPaymentMethodsByCodeRow, actor auth.PermissionSet, flag func(string)) (uuid.NullUUID, *kasbon, error) {
	var k *kasbon
	for _, pay := range p.Payments {
		if methods[pay.MethodCode].Kind != kindReceivable {
			continue
		}
		if k != nil {
			return uuid.NullUUID{}, nil, rejectKasbon(customersapi.RejectTooManyReceivable, "Kasbon lebih dari satu",
				"Satu penjualan paling banyak satu pembayaran kasbon.")
		}
		if pay.DueDate == nil {
			return uuid.NullUUID{}, nil, rejectKasbon(customersapi.RejectDueDateRequired, "Kasbon tanpa jatuh tempo",
				"Pembayaran kasbon %s wajib punya due_date (YYYY-MM-DD).", pay.ID)
		}
		due, ok := customersapi.ParseDate(*pay.DueDate)
		sold := p.Order.CreatedAt.UTC()
		if !ok || due.Before(sold.AddDate(0, 0, -2)) || due.After(sold.AddDate(2, 0, 0)) {
			return uuid.NullUUID{}, nil, rejectKasbon(customersapi.RejectDueDateRequired, "Jatuh tempo kasbon tidak valid",
				"due_date %q harus tanggal YYYY-MM-DD, tidak sebelum hari penjualan dan paling lama dua tahun.", *pay.DueDate)
		}
		k = &kasbon{pay: pay, due: due}
	}

	if p.Order.CustomerID == nil || *p.Order.CustomerID == uuid.Nil {
		if k != nil {
			return uuid.NullUUID{}, nil, rejectKasbon(customersapi.RejectCustomerRequired, "Kasbon tanpa pelanggan",
				"Penjualan dengan kasbon wajib punya order.customer_id.")
		}
		return uuid.NullUUID{}, nil, nil
	}
	customer := *p.Order.CustomerID
	// With kasbon the customer row is locked until the sale commits, so a concurrent kasbon for the
	// same customer is checked against this one (rule 4).
	credit, err := customersapi.CreditOf(ctx, tx, d.BusinessID, customer, k != nil)
	if err != nil {
		return uuid.NullUUID{}, nil, err
	}
	if !credit.Found {
		if k != nil {
			return uuid.NullUUID{}, nil, rejectKasbon(customersapi.RejectUnknownCustomer, "Pelanggan tidak dikenal",
				"Pelanggan %s tidak ada di usaha ini.", customer)
		}
		flag(customersapi.ReviewCustomerUnknown)
		return uuid.NullUUID{}, nil, nil
	}
	if k == nil {
		return nullUUID(customer), nil, nil
	}
	if credit.Archived {
		return uuid.NullUUID{}, nil, rejectKasbon(customersapi.RejectCustomerArchived, "Pelanggan sudah diarsipkan",
			"Pelanggan %s sudah diarsipkan; kasbon tidak bisa dicatat untuknya.", customer)
	}
	if k.pay.Amount > total {
		return uuid.NullUUID{}, nil, rejectKasbon(customersapi.RejectReceivableOver, "Kasbon melebihi total",
			"Kasbon Rp%d lebih besar dari total pesanan Rp%d.", k.pay.Amount, total)
	}
	k.customer = customer

	if !actor.Has(auth.ReceivableCreate) {
		flag(customersapi.ReviewActorPermission)
	}
	if credit.OverLimit(k.pay.Amount) && !actor.Has(auth.ReceivableOverLimit) {
		dec, err := staffapi.Require(ctx, tx, d, m, staffapi.Action{
			Permission: auth.ReceivableOverLimit, TargetType: customersapi.TargetReceivable, TargetID: k.pay.ID,
		})
		var ae *apperr.Error
		switch {
		case err == nil:
			k.approvedBy = dec.ApprovedBy
			if dec.Review != "" {
				flag(staffapi.ReviewApproverChanged)
			}
		case errors.As(err, &ae) && approvalRefusals[ae.Code()]:
			k.overLimit = true
			flag(customersapi.ReviewOverLimit)
		default:
			return uuid.NullUUID{}, nil, err
		}
	}
	return nullUUID(customer), k, nil
}

// openKasbon stores the receivable of the sale, after the order and its payments exist.
func openKasbon(ctx context.Context, tx pgx.Tx, d syncapi.Device, m syncapi.Mutation, k *kasbon, orderID uuid.UUID, at time.Time) error {
	if k == nil {
		return nil
	}
	return customersapi.OpenReceivable(ctx, tx, d.BusinessID, customersapi.NewReceivable{
		ID: k.pay.ID, CustomerID: k.customer, OrderID: orderID, Amount: k.pay.Amount, DueDate: k.due,
		CreatedBy: m.ActorID, ApprovedBy: k.approvedBy, OverLimit: k.overLimit, CreatedAt: at,
		OutletID: nullUUID(d.OutletID), DeviceID: nullUUID(d.ID),
	})
}

// linkCustomer sets the customer of an open bill being paid, when it has none yet.
func linkCustomer(ctx context.Context, tx pgx.Tx, d syncapi.Device, orderID uuid.UUID, customer uuid.NullUUID) error {
	if !customer.Valid {
		return nil
	}
	return store.New(tx).SetOrderCustomer(ctx, store.SetOrderCustomerParams{BusinessID: d.BusinessID, ID: orderID, CustomerID: customer})
}

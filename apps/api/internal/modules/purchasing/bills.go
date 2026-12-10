package purchasing

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/modules/purchasing/api"
	"pos/api/internal/modules/purchasing/store"
)

// maxPayment bounds one payment: no bill can be larger (MaxLines lines of the largest line total).
const maxPayment int64 = 1_000_000_000_000_000

func billStatus(amount, paid int64, due, today time.Time) (string, int) {
	switch {
	case paid >= amount:
		return api.BillsPaid, 0
	case due.Before(today):
		return api.BillsOverdue, int(today.Sub(due).Hours() / 24)
	}
	return api.BillsOpen, 0
}

func billOf(id, supplier uuid.UUID, supplierName string, order, receipt, outlet uuid.UUID, number string,
	amount, paid int64, due, created, today time.Time) api.Bill {
	status, late := billStatus(amount, paid, due, today)
	return api.Bill{
		ID: id, Number: number, SupplierID: supplier, SupplierName: supplierName, OrderID: order, ReceiptID: receipt,
		OutletID: outlet, Amount: amount, Paid: paid, Balance: amount - paid, DueDate: due, DaysOverdue: late,
		Status: status, CreatedAt: created,
	}
}

func paymentOf(p store.SupplierPayment) api.Payment {
	return api.Payment{ID: p.ID, BillID: p.BillID, Amount: p.Amount, Method: p.Method, PaidAt: p.PaidAt, Note: p.Note.String, CreatedBy: p.CreatedBy}
}

func (s *Service) loadBill(ctx context.Context, q *store.Queries, businessID, id uuid.UUID, outlets []uuid.UUID, today time.Time) (api.Bill, error) {
	all, list := scopeArgs(outlets)
	rows, err := q.ListBills(ctx, store.ListBillsParams{
		BusinessID: businessID, AllOutlets: all, Outlets: list, ID: nullID(id), Status: api.BillsAll, Today: today, RowLimit: 1,
	})
	if err != nil {
		return api.Bill{}, fmt.Errorf("purchasing: bill %s: %w", id, err)
	}
	if len(rows) == 0 {
		return api.Bill{}, api.ErrBillNotFound
	}
	r := rows[0]
	b := billOf(r.ID, r.SupplierID, r.SupplierName, r.OrderID, r.ReceiptID, r.OutletID, r.Number, r.Amount, r.Paid, r.DueDate, r.CreatedAt, today)
	pays, err := q.PaymentsOfBill(ctx, store.PaymentsOfBillParams{BusinessID: businessID, BillID: id})
	if err != nil {
		return api.Bill{}, fmt.Errorf("purchasing: payments of %s: %w", id, err)
	}
	b.Payments = make([]api.Payment, 0, len(pays))
	for _, p := range pays {
		b.Payments = append(b.Payments, paymentOf(p))
	}
	return b, nil
}

// Bills implements api.Service: open bills first, by due date (the oldest debt on top).
func (s *Service) Bills(ctx context.Context, businessID uuid.UUID, f api.BillFilter) ([]api.Bill, error) {
	status := f.Status
	switch status {
	case api.BillsOpen, api.BillsOverdue, api.BillsPaid, api.BillsAll:
	case "":
		status = api.BillsOpen
	default:
		return nil, api.ErrInvalidPayment.WithDetail("Status tagihan tidak dikenal.")
	}
	out := []api.Bill{}
	err := s.read(ctx, businessID, func(tx pgx.Tx, q *store.Queries, _ map[string]bool) error {
		today, err := s.today(ctx, tx, businessID)
		if err != nil {
			return err
		}
		all, list := scopeArgs(f.Outlets)
		arg := store.ListBillsParams{
			BusinessID: businessID, AllOutlets: all, Outlets: list, Status: status, Today: today,
			RowLimit: limitOf(f.Limit), RowOffset: offsetOf(f.Offset),
		}
		if f.SupplierID != nil {
			arg.SupplierID = nullID(*f.SupplierID)
		}
		rows, err := q.ListBills(ctx, arg)
		if err != nil {
			return fmt.Errorf("purchasing: list bills: %w", err)
		}
		for _, r := range rows {
			out = append(out, billOf(r.ID, r.SupplierID, r.SupplierName, r.OrderID, r.ReceiptID, r.OutletID, r.Number, r.Amount, r.Paid, r.DueDate, r.CreatedAt, today))
		}
		return nil
	})
	return out, err
}

// Bill implements api.Service.
func (s *Service) Bill(ctx context.Context, businessID, id uuid.UUID, outlets []uuid.UUID) (api.Bill, error) {
	var out api.Bill
	err := s.read(ctx, businessID, func(tx pgx.Tx, q *store.Queries, _ map[string]bool) error {
		today, err := s.today(ctx, tx, businessID)
		if err != nil {
			return err
		}
		out, err = s.loadBill(ctx, q, businessID, id, outlets, today)
		return err
	})
	return out, err
}

// Pay implements api.Service: appends a payment and adds it to the paid total of the bill, in one
// transaction. Paying more than the balance is refused. The same payment id sent again returns the bill.
func (s *Service) Pay(ctx context.Context, businessID, billID uuid.UUID, in api.PaymentInput, outlets []uuid.UUID, by api.Actor) (api.Bill, error) {
	note, noteOK := textOK(in.Note, 200)
	if in.ID == uuid.Nil || in.Amount < 1 || in.Amount > maxPayment || !noteOK ||
		(in.Method != api.MethodCash && in.Method != api.MethodTransfer) {
		return api.Bill{}, api.ErrInvalidPayment
	}
	var out api.Bill
	err := s.write(ctx, businessID, func(tx pgx.Tx, q *store.Queries, _ map[string]bool) error {
		today, err := s.today(ctx, tx, businessID)
		if err != nil {
			return err
		}
		b, err := q.GetBillForUpdate(ctx, store.GetBillForUpdateParams{BusinessID: businessID, ID: billID})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !inScope(outlets, b.OutletID)) {
			return api.ErrBillNotFound
		}
		if err != nil {
			return fmt.Errorf("purchasing: lock bill %s: %w", billID, err)
		}
		if prev, err := q.GetPayment(ctx, store.GetPaymentParams{BusinessID: businessID, ID: in.ID}); err == nil {
			if prev.BillID != billID || prev.Amount != in.Amount {
				return api.ErrPaymentIDTaken
			}
			out, err = s.loadBill(ctx, q, businessID, billID, outlets, today)
			return err
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("purchasing: payment %s: %w", in.ID, err)
		}
		paidAt := s.now().UTC()
		if in.PaidAt != nil {
			paidAt = in.PaidAt.UTC()
		}
		// A payment is dated between the day the bill was made and now (a few minutes of clock skew
		// allowed): a date outside that moves the books and the report of another period (m7).
		if paidAt.Before(b.CreatedAt.Truncate(24*time.Hour)) || paidAt.After(s.now().Add(5*time.Minute)) {
			return api.ErrInvalidPayment.WithDetail("Tanggal bayar harus antara tanggal tagihan dibuat dan sekarang.")
		}
		paid, err := q.AddPaid(ctx, store.AddPaidParams{BusinessID: businessID, ID: billID, Amount: in.Amount})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrPaymentExceeds.WithDetail("Sisa hutang tagihan %s tinggal %d.", b.Number, b.Amount-b.Paid)
		}
		if err != nil {
			return fmt.Errorf("purchasing: pay bill %s: %w", billID, err)
		}
		if _, err := q.InsertPayment(ctx, store.InsertPaymentParams{
			ID: in.ID, BusinessID: businessID, BillID: billID, SupplierID: b.SupplierID, Amount: in.Amount, Method: in.Method,
			PaidAt: paidAt, Note: text(note), CreatedBy: by.MembershipID,
		}); errors.Is(err, pgx.ErrNoRows) { // the id belongs to another business
			return api.ErrPaymentIDTaken
		} else if err != nil {
			return fmt.Errorf("purchasing: insert payment: %w", err)
		}
		status, _ := billStatus(b.Amount, paid, b.DueDate, today)
		if err := publish(ctx, tx, businessID, api.EventPaymentCreated, b.OutletID, by.MembershipID, paidAt, map[string]any{
			"payment_id": in.ID, "bill_id": billID, "bill_number": b.Number, "supplier_id": b.SupplierID, "receipt_id": b.ReceiptID,
			"amount": in.Amount, "method": in.Method, "paid_at": paidAt.Format(time.RFC3339), "bill_balance": b.Amount - paid,
			"bill_status": status,
		}); err != nil {
			return err
		}
		out, err = s.loadBill(ctx, q, businessID, billID, outlets, today)
		return err
	})
	return out, err
}

// Summary implements api.Service.
func (s *Service) Summary(ctx context.Context, businessID uuid.UUID, outlets []uuid.UUID) (api.Summary, error) {
	var out api.Summary
	err := s.read(ctx, businessID, func(tx pgx.Tx, q *store.Queries, _ map[string]bool) error {
		today, err := s.today(ctx, tx, businessID)
		if err != nil {
			return err
		}
		all, list := scopeArgs(outlets)
		r, err := q.PayablesSummary(ctx, store.PayablesSummaryParams{
			BusinessID: businessID, AllOutlets: all, Outlets: list, Today: today, Soon: today.AddDate(0, 0, 7),
			D30: today.AddDate(0, 0, -30), D60: today.AddDate(0, 0, -60), D90: today.AddDate(0, 0, -90),
		})
		if err != nil {
			return fmt.Errorf("purchasing: payables summary: %w", err)
		}
		out = api.Summary{
			Outstanding: r.Outstanding, OpenCount: r.OpenCount, Overdue: r.Overdue, OverdueCount: r.OverdueCount,
			DueSoon: r.DueSoon, DueSoonCount: r.DueSoonCount,
			Aging: api.Aging{Current: r.BucketCurrent, Days1To30: r.Bucket130, Days31To60: r.Bucket3160, Days61To90: r.Bucket6190, Over90: r.BucketOver90},
		}
		return nil
	})
	return out, err
}

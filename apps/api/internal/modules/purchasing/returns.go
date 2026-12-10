package purchasing

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	stockapi "pos/api/internal/core/stock/api"
	"pos/api/internal/modules/purchasing/api"
	"pos/api/internal/modules/purchasing/store"
	"pos/api/internal/platform/auth"
)

// Returns to a supplier (PAR-13). A return is a document: draft (editable), sent (the goods left, stock went down,
// the value was settled), or cancelled (a draft that was not sent). Nothing is deleted. Sending writes, in one
// transaction: a negative stock movement per line, the credit note of the return, and, for SettleBill, the credit
// spent on the open bills of the supplier at the outlet (oldest due first). A credit left over stays a credit note.

type returnLine struct {
	ID       uuid.UUID
	Variant  uuid.UUID
	Name     string
	Qty      int64
	UnitCost int64
}

// resolveReturnLines checks the lines of a draft and reads the name of every variant.
func resolveReturnLines(ctx context.Context, q *store.Queries, businessID, supplierID uuid.UUID, in []api.ReturnLineInput) ([]returnLine, int64, error) {
	if len(in) > api.MaxLines {
		return nil, 0, api.ErrInvalidReturn.WithDetail("Satu retur paling banyak %d barang.", api.MaxLines)
	}
	ids := make([]uuid.UUID, 0, len(in))
	for _, l := range in {
		ids = append(ids, l.VariantID)
	}
	last := map[uuid.UUID]int64{}
	if len(ids) > 0 {
		rows, err := q.LastPurchaseCosts(ctx, store.LastPurchaseCostsParams{BusinessID: businessID, SupplierID: supplierID, Ids: ids})
		if err != nil {
			return nil, 0, fmt.Errorf("purchasing: last costs: %w", err)
		}
		for _, r := range rows {
			last[r.VariantID] = r.UnitCost
		}
	}
	ceiling := map[uuid.UUID]int64{}
	if len(ids) > 0 {
		rows, err := q.MaxPurchaseCosts(ctx, store.MaxPurchaseCostsParams{BusinessID: businessID, SupplierID: supplierID, Ids: ids})
		if err != nil {
			return nil, 0, fmt.Errorf("purchasing: max costs: %w", err)
		}
		for _, r := range rows {
			ceiling[r.VariantID] = r.UnitCost
		}
	}
	out := make([]returnLine, 0, len(in))
	seen := map[uuid.UUID]bool{}
	var total int64
	for i, l := range in {
		qty, err := parseQty(l.Qty)
		if err != nil {
			return nil, 0, api.ErrInvalidReturn.WithDetail("Baris %d: %s.", i+1, err.Error())
		}
		if l.VariantID == uuid.Nil || seen[l.VariantID] {
			return nil, 0, api.ErrInvalidReturn.WithDetail("Baris %d: barang kosong atau dobel.", i+1)
		}
		seen[l.VariantID] = true
		cost := last[l.VariantID]
		if l.UnitCost != nil {
			cost = *l.UnitCost
		}
		if cost < 0 || cost > api.MaxUnitCost {
			return nil, 0, api.ErrInvalidReturn.WithDetail("Baris %d: harga satuan harus antara 0 dan %d.", i+1, api.MaxUnitCost)
		}
		// A return is priced at what was paid to this supplier, never above it (the credit note and the inventory journal follow it).
		if cost > ceiling[l.VariantID] {
			return nil, 0, api.ErrInvalidReturn.WithDetail("Baris %d: harga satuan retur tidak boleh di atas harga terima dari supplier ini (%d).", i+1, ceiling[l.VariantID])
		}
		// An archived variant may still go back to the supplier it was bought from.
		v, err := q.VariantForPurchase(ctx, store.VariantForPurchaseParams{BusinessID: businessID, ID: l.VariantID})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, 0, api.ErrItemUnknown
		}
		if err != nil {
			return nil, 0, fmt.Errorf("purchasing: variant %s: %w", l.VariantID, err)
		}
		if !v.TrackStock {
			return nil, 0, api.ErrItemNotTracked.WithDetail("Nyalakan lacak stok produk %s dulu.", v.ProductName)
		}
		name := v.ProductName
		if v.VariantName != "" {
			name += " - " + v.VariantName
		}
		id := l.ID
		if id == uuid.Nil {
			id = uuid.Must(uuid.NewV7())
		}
		out = append(out, returnLine{ID: id, Variant: l.VariantID, Name: name, Qty: qty, UnitCost: cost})
		total += lineTotal(cost, qty)
	}
	return out, total, nil
}

// checkReturnHeader validates the supplier and outlet of a draft inside the transaction. A supplier that was
// archived since may still receive goods back.
func checkReturnHeader(ctx context.Context, q *store.Queries, businessID uuid.UUID, in api.ReturnInput, outlets []uuid.UUID) error {
	if in.SupplierID == uuid.Nil || in.OutletID == uuid.Nil {
		return api.ErrInvalidReturn.WithDetail("Supplier dan outlet wajib.")
	}
	if _, ok := textOK(in.Note, 200); !ok {
		return api.ErrInvalidReturn.WithDetail("Catatan paling banyak 200 karakter.")
	}
	if _, err := q.GetSupplier(ctx, store.GetSupplierParams{BusinessID: businessID, ID: in.SupplierID}); errors.Is(err, pgx.ErrNoRows) {
		return api.ErrInvalidReturn.WithDetail("Supplier tidak ditemukan.")
	} else if err != nil {
		return fmt.Errorf("purchasing: supplier %s: %w", in.SupplierID, err)
	}
	if !inScope(outlets, in.OutletID) {
		return auth.ErrOutletOutOfScope
	}
	o, err := q.OutletForPurchase(ctx, store.OutletForPurchaseParams{BusinessID: businessID, ID: in.OutletID})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && o.Archived) {
		return api.ErrOutletInvalid
	}
	if err != nil {
		return fmt.Errorf("purchasing: outlet %s: %w", in.OutletID, err)
	}
	return nil
}

func storeReturnLines(ctx context.Context, q *store.Queries, businessID, returnID uuid.UUID, lines []returnLine) error {
	for i, l := range lines {
		if err := q.InsertReturnLine(ctx, store.InsertReturnLineParams{
			ID: l.ID, BusinessID: businessID, ReturnID: returnID, Position: int32(i), VariantID: l.Variant, Name: l.Name,
			Qty: l.Qty, UnitCost: l.UnitCost, LineTotal: lineTotal(l.UnitCost, l.Qty),
		}); err != nil {
			return fmt.Errorf("purchasing: return line: %w", err)
		}
	}
	return nil
}

func returnOf(h store.ReturnHeadersRow) api.Return {
	r := api.Return{
		ID: h.ID, Number: h.Number, Status: h.Status, Settlement: h.Settlement.String, SupplierID: h.SupplierID,
		SupplierName: h.SupplierName, OutletID: h.OutletID, OutletName: h.OutletName, Note: h.Note.String, Total: h.Total,
		LineCount: int(h.LineCount), CreatedAt: h.CreatedAt, SentAt: h.SentAt, CancelledAt: h.CancelledAt, CreditID: h.CreditID,
	}
	if h.CreditID.Valid {
		r.CreditAmount, r.CreditUsed = h.CreditAmount.Int64, h.CreditUsed.Int64
	}
	return r
}

// loadReturn reads one return with its lines. A return outside the scope is not found.
func loadReturn(ctx context.Context, q *store.Queries, businessID, id uuid.UUID, outlets []uuid.UUID) (api.Return, error) {
	all, list := scopeArgs(outlets)
	rows, err := q.ReturnHeaders(ctx, store.ReturnHeadersParams{
		BusinessID: businessID, AllOutlets: all, Outlets: list, ID: nullID(id), RowLimit: 1,
	})
	if err != nil {
		return api.Return{}, fmt.Errorf("purchasing: return %s: %w", id, err)
	}
	if len(rows) == 0 {
		return api.Return{}, api.ErrNotFound
	}
	r := returnOf(rows[0])
	lines, err := q.ReturnLines(ctx, store.ReturnLinesParams{BusinessID: businessID, ReturnID: id})
	if err != nil {
		return api.Return{}, fmt.Errorf("purchasing: return lines %s: %w", id, err)
	}
	r.Lines = make([]api.ReturnLine, 0, len(lines))
	for _, l := range lines {
		r.Lines = append(r.Lines, api.ReturnLine{
			ID: l.ID, VariantID: l.VariantID, Name: l.Name, Qty: formatQty(l.Qty), UnitCost: l.UnitCost, LineTotal: l.LineTotal,
		})
	}
	return r, nil
}

// lockReturn locks a return for a change; one outside the scope is not found.
func lockReturn(ctx context.Context, q *store.Queries, businessID, id uuid.UUID, outlets []uuid.UUID) (store.PurchaseReturn, error) {
	r, err := q.GetReturnForUpdate(ctx, store.GetReturnForUpdateParams{BusinessID: businessID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !inScope(outlets, r.OutletID)) {
		return r, api.ErrNotFound
	}
	if err != nil {
		return r, fmt.Errorf("purchasing: lock return %s: %w", id, err)
	}
	return r, nil
}

// CreateReturn implements api.Advanced: a new draft. The same id sent again returns the stored return.
func (s *Service) CreateReturn(ctx context.Context, businessID uuid.UUID, in api.ReturnInput, outlets []uuid.UUID, by api.Actor) (api.Return, error) {
	if in.ID == uuid.Nil {
		return api.Return{}, api.ErrInvalidReturn.WithDetail("id wajib.")
	}
	var out api.Return
	err := s.write(ctx, businessID, func(_ pgx.Tx, q *store.Queries, _ map[string]bool) error {
		if _, err := lockReturn(ctx, q, businessID, in.ID, nil); err == nil {
			var lerr error
			if out, lerr = loadReturn(ctx, q, businessID, in.ID, outlets); lerr != nil {
				return api.ErrReturnIDTaken
			}
			return nil
		} else if !errors.Is(err, api.ErrNotFound) {
			return err
		}
		if err := checkReturnHeader(ctx, q, businessID, in, outlets); err != nil {
			return err
		}
		lines, total, err := resolveReturnLines(ctx, q, businessID, in.SupplierID, in.Lines)
		if err != nil {
			return err
		}
		number, err := nextNumber(ctx, q, businessID, "PR")
		if err != nil {
			return err
		}
		if _, err := q.InsertReturn(ctx, store.InsertReturnParams{
			ID: in.ID, BusinessID: businessID, Number: number, SupplierID: in.SupplierID, OutletID: in.OutletID,
			Note: text(trim(in.Note)), Total: total, CreatedBy: by.MembershipID,
		}); errors.Is(err, pgx.ErrNoRows) { // the id belongs to another business
			return api.ErrReturnIDTaken
		} else if err != nil {
			return fmt.Errorf("purchasing: insert return: %w", err)
		}
		if err := storeReturnLines(ctx, q, businessID, in.ID, lines); err != nil {
			return err
		}
		out, err = loadReturn(ctx, q, businessID, in.ID, outlets)
		return err
	})
	return out, err
}

// Returns implements api.Advanced.
func (s *Service) Returns(ctx context.Context, businessID uuid.UUID, f api.ReturnFilter) ([]api.Return, error) {
	out := []api.Return{}
	err := s.read(ctx, businessID, func(_ pgx.Tx, q *store.Queries, _ map[string]bool) error {
		all, list := scopeArgs(f.Outlets)
		arg := store.ReturnHeadersParams{
			BusinessID: businessID, AllOutlets: all, Outlets: list, Status: f.Status, RowLimit: limitOf(f.Limit), RowOffset: offsetOf(f.Offset),
		}
		if f.SupplierID != nil {
			arg.SupplierID = nullID(*f.SupplierID)
		}
		rows, err := q.ReturnHeaders(ctx, arg)
		if err != nil {
			return fmt.Errorf("purchasing: list returns: %w", err)
		}
		for _, h := range rows {
			out = append(out, returnOf(h))
		}
		return nil
	})
	return out, err
}

// Return implements api.Advanced.
func (s *Service) Return(ctx context.Context, businessID, id uuid.UUID, outlets []uuid.UUID) (api.Return, error) {
	var out api.Return
	err := s.read(ctx, businessID, func(_ pgx.Tx, q *store.Queries, _ map[string]bool) error {
		var err error
		out, err = loadReturn(ctx, q, businessID, id, outlets)
		return err
	})
	return out, err
}

// SetReturn implements api.Advanced: replaces supplier, outlet, note and all lines of a draft.
func (s *Service) SetReturn(ctx context.Context, businessID, id uuid.UUID, in api.ReturnInput, outlets []uuid.UUID) (api.Return, error) {
	var out api.Return
	err := s.write(ctx, businessID, func(_ pgx.Tx, q *store.Queries, _ map[string]bool) error {
		r, err := lockReturn(ctx, q, businessID, id, outlets)
		if err != nil {
			return err
		}
		if r.Status != api.ReturnDraft {
			return api.ErrReturnNotDraft
		}
		if err := checkReturnHeader(ctx, q, businessID, in, outlets); err != nil {
			return err
		}
		lines, total, err := resolveReturnLines(ctx, q, businessID, in.SupplierID, in.Lines)
		if err != nil {
			return err
		}
		if err := q.DeleteReturnLines(ctx, store.DeleteReturnLinesParams{BusinessID: businessID, ReturnID: id}); err != nil {
			return fmt.Errorf("purchasing: clear return lines %s: %w", id, err)
		}
		if err := storeReturnLines(ctx, q, businessID, id, lines); err != nil {
			return err
		}
		if err := q.UpdateReturnDraft(ctx, store.UpdateReturnDraftParams{
			BusinessID: businessID, ID: id, SupplierID: in.SupplierID, OutletID: in.OutletID, Note: text(trim(in.Note)), Total: total,
		}); err != nil {
			return fmt.Errorf("purchasing: update return %s: %w", id, err)
		}
		out, err = loadReturn(ctx, q, businessID, id, outlets)
		return err
	})
	return out, err
}

// CancelReturn implements api.Advanced: only a draft. A cancelled return answers as it is.
func (s *Service) CancelReturn(ctx context.Context, businessID, id uuid.UUID, outlets []uuid.UUID, by api.Actor) (api.Return, error) {
	var out api.Return
	err := s.write(ctx, businessID, func(_ pgx.Tx, q *store.Queries, _ map[string]bool) error {
		r, err := lockReturn(ctx, q, businessID, id, outlets)
		if err != nil {
			return err
		}
		switch r.Status {
		case api.ReturnCancelled:
		case api.ReturnDraft:
			if err := q.MarkReturnCancelled(ctx, store.MarkReturnCancelledParams{BusinessID: businessID, ID: id}); err != nil {
				return fmt.Errorf("purchasing: cancel return %s: %w", id, err)
			}
			if err := audit(ctx, q, businessID, by, "purchasing.return_cancelled", id, map[string]any{"number": r.Number}); err != nil {
				return err
			}
		default:
			return api.ErrReturnNotDraft
		}
		out, err = loadReturn(ctx, q, businessID, id, outlets)
		return err
	})
	return out, err
}

// creditNumber turns the number of a return into the number of its credit note: PR-00007 becomes NK-00007.
func creditNumber(returnNumber string) string {
	return "NK-" + strings.TrimPrefix(returnNumber, "PR-")
}

// SendReturn implements api.Advanced.
func (s *Service) SendReturn(ctx context.Context, businessID, id uuid.UUID, settlement string, outlets []uuid.UUID, by api.Actor) (api.Return, error) {
	if settlement != api.SettleBill && settlement != api.SettleCredit {
		return api.Return{}, api.ErrInvalidReturn.WithDetail("Cara penyelesaian: pilih bill atau credit.")
	}
	var out api.Return
	err := s.write(ctx, businessID, func(tx pgx.Tx, q *store.Queries, _ map[string]bool) error {
		r, err := lockReturn(ctx, q, businessID, id, outlets)
		if err != nil {
			return err
		}
		switch r.Status {
		case api.ReturnSent:
			out, err = loadReturn(ctx, q, businessID, id, outlets)
			return err
		case api.ReturnDraft:
		default:
			return api.ErrReturnNotDraft
		}
		lines, err := q.ReturnLines(ctx, store.ReturnLinesParams{BusinessID: businessID, ReturnID: id})
		if err != nil {
			return fmt.Errorf("purchasing: return lines %s: %w", id, err)
		}
		if len(lines) == 0 {
			return api.ErrReturnEmpty
		}
		now := s.now().UTC()
		stockLines := make([]stockapi.PurchaseReturnLine, 0, len(lines))
		for _, l := range lines {
			stockLines = append(stockLines, stockapi.PurchaseReturnLine{LineID: l.ID, VariantID: l.VariantID, Qty: formatQty(l.Qty)})
		}
		if err := s.stock.ReturnPurchase(ctx, tx, businessID, stockapi.PurchaseReturn{
			ReturnID: id, Number: r.Number, OutletID: r.OutletID, Lines: stockLines, CreatedBy: by.MembershipID, At: now,
		}); err != nil {
			return err
		}
		if err := q.MarkReturnSent(ctx, store.MarkReturnSentParams{BusinessID: businessID, ID: id, Settlement: text(settlement), SentAt: &now}); err != nil {
			return fmt.Errorf("purchasing: send return %s: %w", id, err)
		}

		var creditID uuid.NullUUID
		var onBills int64
		if r.Total > 0 {
			cid := derivedID("credit", id.String())
			if _, err := q.InsertCredit(ctx, store.InsertCreditParams{
				ID: cid, BusinessID: businessID, SupplierID: r.SupplierID, ReturnID: id, Number: creditNumber(r.Number), Amount: r.Total,
			}); err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("purchasing: insert credit: %w", err)
			}
			creditID = nullID(cid)
			if settlement == api.SettleBill {
				if onBills, err = settleOnBills(ctx, q, businessID, r, cid, by, now); err != nil {
					return err
				}
			}
		}
		payload := map[string]any{
			"return_id": id, "return_number": r.Number, "supplier_id": r.SupplierID, "total": r.Total, "line_count": len(lines),
			"settlement": settlement, "credit_id": nil, "settled_on_bills": onBills, "credit_left": r.Total - onBills,
		}
		if creditID.Valid {
			payload["credit_id"] = creditID.UUID
		}
		if err := publish(ctx, tx, businessID, api.EventReturnSent, r.OutletID, by.MembershipID, now, payload); err != nil {
			return err
		}
		if err := audit(ctx, q, businessID, by, "purchasing.return_sent", id, map[string]any{
			"number": r.Number, "total": r.Total, "settlement": settlement, "settled_on_bills": onBills,
		}); err != nil {
			return err
		}
		out, err = loadReturn(ctx, q, businessID, id, outlets)
		return err
	})
	return out, err
}

// settleOnBills spends the credit note of a return on the open bills of its supplier at its outlet, oldest due date
// first, and answers how much it settled. What is left stays on the credit note.
func settleOnBills(ctx context.Context, q *store.Queries, businessID uuid.UUID, r store.PurchaseReturn, creditID uuid.UUID, by api.Actor, at time.Time) (int64, error) {
	bills, err := q.OpenBillsOfSupplierOutlet(ctx, store.OpenBillsOfSupplierOutletParams{BusinessID: businessID, SupplierID: r.SupplierID, OutletID: r.OutletID})
	if err != nil {
		return 0, fmt.Errorf("purchasing: open bills of %s: %w", r.SupplierID, err)
	}
	left := r.Total
	var settled int64
	for _, b := range bills {
		if left == 0 {
			break
		}
		take := min(left, b.Amount-b.Paid)
		useID := derivedID("credit-use", r.ID.String(), b.ID.String())
		if err := spendCredit(ctx, q, businessID, creditID, creditNumber(r.Number), b.ID, b.SupplierID, take, useID, by, at); err != nil {
			return 0, err
		}
		left -= take
		settled += take
	}
	return settled, nil
}

// spendCredit spends amount of a locked credit note on a locked bill: the credit note is used up by that much, the
// bill is paid by that much (a payment of method "credit", which is not cash), and the use is recorded. All in the
// caller's transaction. Amounts that do not fit are refused with the code of the side that is short.
func spendCredit(ctx context.Context, q *store.Queries, businessID, creditID uuid.UUID, creditNo string, billID, supplierID uuid.UUID,
	amount int64, useID uuid.UUID, by api.Actor, at time.Time) error {
	if _, err := q.AddCreditUsed(ctx, store.AddCreditUsedParams{BusinessID: businessID, ID: creditID, Amount: amount}); errors.Is(err, pgx.ErrNoRows) {
		return api.ErrCreditExceeds
	} else if err != nil {
		return fmt.Errorf("purchasing: use credit %s: %w", creditID, err)
	}
	if _, err := q.AddPaid(ctx, store.AddPaidParams{BusinessID: businessID, ID: billID, Amount: amount}); errors.Is(err, pgx.ErrNoRows) {
		return api.ErrPaymentExceeds
	} else if err != nil {
		return fmt.Errorf("purchasing: credit pays bill %s: %w", billID, err)
	}
	payID := derivedID("credit-payment", useID.String())
	if _, err := q.InsertPayment(ctx, store.InsertPaymentParams{
		ID: payID, BusinessID: businessID, BillID: billID, SupplierID: supplierID, Amount: amount, Method: api.MethodCredit,
		PaidAt: at, Note: text("Nota kredit " + creditNo), CreatedBy: by.MembershipID,
	}); err != nil {
		return fmt.Errorf("purchasing: credit payment: %w", err)
	}
	if _, err := q.InsertCreditUse(ctx, store.InsertCreditUseParams{
		ID: useID, BusinessID: businessID, CreditID: creditID, BillID: billID, PaymentID: payID, Amount: amount, CreatedBy: by.MembershipID,
	}); err != nil {
		return fmt.Errorf("purchasing: credit use: %w", err)
	}
	return nil
}

func creditOf(c store.ListCreditsRow) api.Credit {
	return api.Credit{
		ID: c.ID, Number: c.Number, SupplierID: c.SupplierID, SupplierName: c.SupplierName, ReturnID: c.ReturnID, OutletID: c.OutletID,
		Amount: c.Amount, Used: c.Used, Balance: c.Balance, CreatedAt: c.CreatedAt,
	}
}

// Credits implements api.Advanced: newest first.
func (s *Service) Credits(ctx context.Context, businessID uuid.UUID, f api.CreditFilter) ([]api.Credit, error) {
	out := []api.Credit{}
	err := s.read(ctx, businessID, func(_ pgx.Tx, q *store.Queries, _ map[string]bool) error {
		all, list := scopeArgs(f.Outlets)
		arg := store.ListCreditsParams{
			BusinessID: businessID, AllOutlets: all, Outlets: list, OnlyOpen: f.OnlyOpen, RowLimit: limitOf(f.Limit), RowOffset: offsetOf(f.Offset),
		}
		if f.SupplierID != nil {
			arg.SupplierID = nullID(*f.SupplierID)
		}
		rows, err := q.ListCredits(ctx, arg)
		if err != nil {
			return fmt.Errorf("purchasing: list credits: %w", err)
		}
		for _, c := range rows {
			out = append(out, creditOf(c))
		}
		return nil
	})
	return out, err
}

// ApplyCredit implements api.Advanced: spends part of a credit note on a bill of the same supplier. The use id is
// the client's; sending it again returns the bill.
func (s *Service) ApplyCredit(ctx context.Context, businessID, billID uuid.UUID, in api.CreditUseInput, outlets []uuid.UUID, by api.Actor) (api.Bill, error) {
	if in.ID == uuid.Nil || in.CreditID == uuid.Nil || in.Amount < 1 || in.Amount > maxPayment {
		return api.Bill{}, api.ErrInvalidCredit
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
		if prev, err := q.GetCreditUse(ctx, store.GetCreditUseParams{BusinessID: businessID, ID: in.ID}); err == nil {
			if prev.BillID != billID || prev.CreditID != in.CreditID || prev.Amount != in.Amount {
				return api.ErrPaymentIDTaken
			}
			out, err = s.loadBill(ctx, q, businessID, billID, outlets, today)
			return err
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("purchasing: credit use %s: %w", in.ID, err)
		}
		c, err := q.GetCreditForUpdate(ctx, store.GetCreditForUpdateParams{BusinessID: businessID, ID: in.CreditID})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !inScope(outlets, c.OutletID)) {
			return api.ErrCreditNotFound
		}
		if err != nil {
			return fmt.Errorf("purchasing: lock credit %s: %w", in.CreditID, err)
		}
		if c.SupplierID != b.SupplierID {
			return api.ErrCreditSupplier
		}
		now := s.now().UTC()
		if err := spendCredit(ctx, q, businessID, c.ID, c.Number, billID, b.SupplierID, in.Amount, in.ID, by, now); err != nil {
			if errors.Is(err, api.ErrCreditExceeds) {
				return api.ErrCreditExceeds.WithDetail("Sisa nota kredit %s tinggal %d.", c.Number, c.Amount-c.Used)
			}
			if errors.Is(err, api.ErrPaymentExceeds) {
				return api.ErrPaymentExceeds.WithDetail("Sisa hutang tagihan %s tinggal %d.", b.Number, b.Amount-b.Paid)
			}
			return err
		}
		if err := audit(ctx, q, businessID, by, "purchasing.credit_used", billID, map[string]any{
			"credit": c.Number, "bill": b.Number, "amount": in.Amount,
		}); err != nil {
			return err
		}
		out, err = s.loadBill(ctx, q, businessID, billID, outlets, today)
		return err
	})
	return out, err
}

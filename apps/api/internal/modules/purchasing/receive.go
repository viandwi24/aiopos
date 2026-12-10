package purchasing

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	stockapi "pos/api/internal/core/stock/api"
	"pos/api/internal/modules/purchasing/api"
	"pos/api/internal/modules/purchasing/store"
)

// receiving is a validated line of a receipt.
type receiving struct {
	Line      store.PurchaseOrderLine
	Qty       int64
	UnitCost  int64
	LineTotal int64
	ID        uuid.UUID // receipt line id: the source of the stock movement
}

func checkReceive(in api.ReceiveInput) (map[uuid.UUID]int64, error) {
	if in.ReceiptID == uuid.Nil {
		return nil, api.ErrInvalidReceipt.WithDetail("receipt_id wajib.")
	}
	if len(in.Lines) == 0 || len(in.Lines) > api.MaxLines {
		return nil, api.ErrInvalidReceipt.WithDetail("Isi 1 sampai %d barang yang diterima.", api.MaxLines)
	}
	if _, ok := textOK(in.Note, 200); !ok {
		return nil, api.ErrInvalidReceipt.WithDetail("Catatan paling banyak 200 karakter.")
	}
	qtys := map[uuid.UUID]int64{}
	for _, l := range in.Lines {
		qty, err := parseQty(l.Qty)
		if err != nil {
			return nil, api.ErrInvalidReceipt.WithDetail("%s.", err.Error())
		}
		if _, dup := qtys[l.OrderLineID]; dup || l.OrderLineID == uuid.Nil {
			return nil, api.ErrInvalidReceipt.WithDetail("Barang kosong atau dobel.")
		}
		if l.UnitCost != nil && (*l.UnitCost < 0 || *l.UnitCost > api.MaxUnitCost) {
			return nil, api.ErrInvalidReceipt.WithDetail("Harga satuan harus antara 0 dan %d.", api.MaxUnitCost)
		}
		qtys[l.OrderLineID] = qty
	}
	return qtys, nil
}

// Receive implements api.Service: records what arrived (a part or all of the order), adds it to stock,
// and creates the bill (hutang) for what it cost, all in one transaction. The receipt id is the
// client's; sending it again answers the order and writes nothing twice.
func (s *Service) Receive(ctx context.Context, businessID, id uuid.UUID, in api.ReceiveInput, outlets []uuid.UUID, by api.Actor) (api.Order, error) {
	qtys, err := checkReceive(in)
	if err != nil {
		return api.Order{}, err
	}
	var out api.Order
	err = s.write(ctx, businessID, func(tx pgx.Tx, q *store.Queries, keys map[string]bool) error {
		o, err := lockOrder(ctx, q, businessID, id, outlets)
		if err != nil {
			return err
		}
		if prev, err := q.GetReceipt(ctx, store.GetReceiptParams{BusinessID: businessID, ID: in.ReceiptID}); err == nil {
			if prev.OrderID != id {
				return api.ErrReceiptIDTaken
			}
			// The same id with other lines or prices is another receipt, not a resend (m11).
			stored, err := q.ReceiptLines(ctx, store.ReceiptLinesParams{BusinessID: businessID, ReceiptID: in.ReceiptID})
			if err != nil {
				return fmt.Errorf("purchasing: lines of receipt %s: %w", in.ReceiptID, err)
			}
			if !sameReceipt(stored, in, qtys) {
				return api.ErrReceiptIDTaken.WithDetail("ID ini sudah dipakai untuk penerimaan dengan isi lain.")
			}
			out, err = loadOrder(ctx, q, businessID, id, outlets)
			return err
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("purchasing: receipt %s: %w", in.ReceiptID, err)
		}
		if o.Status != api.StatusOrdered && o.Status != api.StatusPartial {
			return api.ErrOrderNotReceivable
		}
		outlet, err := q.OutletForPurchase(ctx, store.OutletForPurchaseParams{BusinessID: businessID, ID: o.OutletID})
		if err != nil || outlet.Archived {
			return api.ErrOutletInvalid
		}
		sup, err := q.GetSupplier(ctx, store.GetSupplierParams{BusinessID: businessID, ID: o.SupplierID})
		if err != nil {
			return fmt.Errorf("purchasing: supplier %s: %w", o.SupplierID, err)
		}

		// Lines: each is added to what was received so far, never past what was ordered.
		recv, total, err := s.applyReceived(ctx, q, businessID, id, in, qtys)
		if err != nil {
			return err
		}
		number, err := nextNumber(ctx, q, businessID, "GR")
		if err != nil {
			return err
		}
		now := s.now().UTC()
		// The cost method of the business decides what a receipt does to the cost of a variant. "last": the cost
		// becomes the price of this receipt when the receiver asked for it. "average": the cost becomes the moving
		// average, always (choosing the method is the conscious choice), worked out before the stock moves.
		method, err := costMethod(ctx, q, businessID)
		if err != nil {
			return err
		}
		var steps []averageStep
		if method == api.CostAverage {
			if steps, err = s.planAverages(ctx, tx, businessID, recv); err != nil {
				return err
			}
		}
		costUpdated := (in.UpdateCost || method == api.CostAverage) && anyCost(recv)
		if _, err := q.InsertReceipt(ctx, store.InsertReceiptParams{
			ID: in.ReceiptID, BusinessID: businessID, Number: number, OrderID: id, SupplierID: o.SupplierID, OutletID: o.OutletID,
			Total: total, CostUpdated: costUpdated, Note: text(trim(in.Note)), ReceivedBy: by.MembershipID, ReceivedAt: now,
		}); errors.Is(err, pgx.ErrNoRows) { // the id belongs to another business
			return api.ErrReceiptIDTaken
		} else if err != nil {
			return fmt.Errorf("purchasing: insert receipt: %w", err)
		}
		for i := range recv {
			recv[i].ID = derivedID("receipt-line", in.ReceiptID.String(), recv[i].Line.ID.String())
			r := recv[i]
			if err := q.InsertReceiptLine(ctx, store.InsertReceiptLineParams{
				ID: r.ID, BusinessID: businessID, ReceiptID: in.ReceiptID, OrderLineID: r.Line.ID, ItemKind: r.Line.ItemKind,
				ItemID: r.Line.ItemID, Name: r.Line.Name, Qty: r.Qty, UnitCost: r.UnitCost, LineTotal: r.LineTotal,
			}); err != nil {
				return fmt.Errorf("purchasing: receipt line: %w", err)
			}
		}
		if err := s.addStock(ctx, tx, businessID, keys, o, number, in, recv, steps, method, by, now); err != nil {
			return err
		}
		if err := saveAverages(ctx, q, businessID, in.ReceiptID, steps); err != nil {
			return err
		}

		status := api.StatusPartial
		left, err := q.OrderOutstanding(ctx, store.OrderOutstandingParams{BusinessID: businessID, OrderID: id})
		if err != nil {
			return fmt.Errorf("purchasing: outstanding of %s: %w", id, err)
		}
		if left == 0 {
			status = api.StatusReceived
		}
		if err := q.SetOrderStatus(ctx, store.SetOrderStatusParams{BusinessID: businessID, ID: id, Status: status}); err != nil {
			return fmt.Errorf("purchasing: order %s to %s: %w", id, status, err)
		}

		payload := map[string]any{
			"receipt_id": in.ReceiptID, "receipt_number": number, "order_id": id, "order_number": o.Number,
			"supplier_id": o.SupplierID, "total": total, "line_count": len(recv), "cost_updated": costUpdated,
			"bill_id": nil, "due_date": nil,
		}
		if total > 0 {
			today, err := s.today(ctx, tx, businessID)
			if err != nil {
				return err
			}
			due := today.AddDate(0, 0, int(sup.TermDays))
			if in.DueDate != nil {
				due = time.Date(in.DueDate.Year(), in.DueDate.Month(), in.DueDate.Day(), 0, 0, 0, 0, time.UTC)
			}
			billID := derivedID("bill", in.ReceiptID.String())
			if _, err := q.InsertBill(ctx, store.InsertBillParams{
				ID: billID, BusinessID: businessID, SupplierID: o.SupplierID, ReceiptID: in.ReceiptID, Number: number,
				Amount: total, DueDate: due,
			}); err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("purchasing: insert bill: %w", err)
			}
			payload["bill_id"], payload["due_date"] = billID, due.Format("2006-01-02")
		}
		if err := publish(ctx, tx, businessID, api.EventReceived, o.OutletID, by.MembershipID, now, payload); err != nil {
			return err
		}
		out, err = loadOrder(ctx, q, businessID, id, outlets)
		return err
	})
	return out, err
}

// sameReceipt says whether a resent request holds the lines (and, where given, the prices) of the stored receipt.
func sameReceipt(stored []store.PurchaseReceiptLine, in api.ReceiveInput, qtys map[uuid.UUID]int64) bool {
	if len(stored) != len(qtys) {
		return false
	}
	byLine := map[uuid.UUID]store.PurchaseReceiptLine{}
	for _, l := range stored {
		byLine[l.OrderLineID] = l
	}
	for _, rl := range in.Lines {
		l, ok := byLine[rl.OrderLineID]
		if !ok || l.Qty != qtys[rl.OrderLineID] || (rl.UnitCost != nil && *rl.UnitCost != l.UnitCost) {
			return false
		}
	}
	return true
}

func anyCost(r []receiving) bool {
	for _, l := range r {
		if l.UnitCost > 0 {
			return true
		}
	}
	return false
}

// applyReceived adds the quantities to the order lines and prices them. A line that is not on the
// order is refused; so is a total above what was ordered.
func (s *Service) applyReceived(ctx context.Context, q *store.Queries, businessID, orderID uuid.UUID, in api.ReceiveInput, qtys map[uuid.UUID]int64) ([]receiving, int64, error) {
	lines, err := q.OrderLines(ctx, store.OrderLinesParams{BusinessID: businessID, OrderID: orderID})
	if err != nil {
		return nil, 0, fmt.Errorf("purchasing: order lines %s: %w", orderID, err)
	}
	byID := map[uuid.UUID]store.PurchaseOrderLine{}
	for _, l := range lines {
		byID[l.ID] = l
	}
	var out []receiving
	var total int64
	for _, rl := range in.Lines { // request order, so the receipt reads as it was typed
		line, ok := byID[rl.OrderLineID]
		if !ok {
			return nil, 0, api.ErrInvalidReceipt.WithDetail("Barang %s tidak ada di pembelian ini.", rl.OrderLineID)
		}
		qty := qtys[rl.OrderLineID]
		if line.ItemKind == api.KindIngredient && qty%1000 != 0 {
			return nil, 0, api.ErrInvalidReceipt.WithDetail("Jumlah bahan baku %s harus bilangan bulat.", line.Name)
		}
		if _, err := q.AddReceived(ctx, store.AddReceivedParams{BusinessID: businessID, ID: line.ID, OrderID: orderID, Qty: qty}); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, 0, api.ErrReceiveExceeds.WithDetail("%s: diterima melebihi yang dipesan.", line.Name)
			}
			return nil, 0, fmt.Errorf("purchasing: add received %s: %w", line.ID, err)
		}
		cost := line.UnitCost
		if rl.UnitCost != nil {
			cost = *rl.UnitCost
		}
		lt := lineTotal(cost, qty)
		total += lt
		out = append(out, receiving{Line: line, Qty: qty, UnitCost: cost, LineTotal: lt})
	}
	return out, total, nil
}

// addStock writes the stock IN movements: variants through core stock, ingredients through the port.
func (s *Service) addStock(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, keys map[string]bool, o store.PurchaseOrder, number string,
	in api.ReceiveInput, recv []receiving, steps []averageStep, method string, by api.Actor, at time.Time) error {
	var variants []stockapi.PurchaseLine
	next := 0 // steps follow the variant lines of recv in order
	for _, r := range recv {
		switch r.Line.ItemKind {
		case api.KindVariant:
			cost := r.UnitCost
			if method == api.CostAverage {
				cost = steps[next].Average
				next++
				if r.UnitCost == 0 {
					cost = 0 // free goods carry no price: the cost stays as it is
				}
			}
			variants = append(variants, stockapi.PurchaseLine{LineID: r.ID, VariantID: r.Line.ItemID, Qty: formatQty(r.Qty), UnitCost: cost})
		case api.KindIngredient:
			if s.ingredients == nil || !keys[api.RecipesKey] {
				return api.ErrIngredientsOff
			}
			if err := s.ingredients.Receive(ctx, tx, businessID, api.IngredientReceive{
				LineID: r.ID, ReceiptID: in.ReceiptID, Number: number, IngredientID: r.Line.ItemID, Qty: r.Qty / 1000,
				UnitCost: r.UnitCost, UpdateCost: in.UpdateCost, CreatedBy: by.MembershipID, At: at,
			}); err != nil {
				return err
			}
		}
	}
	if len(variants) == 0 {
		return nil
	}
	// Balance rows are locked in the order of the lines: a stable order (by variant) keeps two receipts
	// that hold the same variants from locking them crosswise (m10).
	sort.SliceStable(variants, func(i, j int) bool { return variants[i].VariantID.String() < variants[j].VariantID.String() })
	return s.stock.ReceivePurchase(ctx, tx, businessID, stockapi.PurchaseReceipt{
		ReceiptID: in.ReceiptID, Number: number, OutletID: o.OutletID, Lines: variants,
		UpdateCost: in.UpdateCost || method == api.CostAverage,
		CreatedBy:  by.MembershipID, At: at,
	})
}

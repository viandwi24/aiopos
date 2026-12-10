package purchasing

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/modules/purchasing/api"
	"pos/api/internal/modules/purchasing/store"
	"pos/api/internal/platform/auth"
)

// item is an order line item resolved against the catalog or the ingredients.
type item struct {
	Name string
	Unit string
}

// resolved is a validated line of an order, ready to store.
type resolved struct {
	ID       uuid.UUID
	Kind     string
	ItemID   uuid.UUID
	Name     string
	Unit     string
	Qty      int64
	UnitCost int64
}

// resolveLines checks the lines of a draft and reads the name and unit of every item. It runs inside
// the caller's transaction.
func (s *Service) resolveLines(ctx context.Context, tx pgx.Tx, q *store.Queries, businessID uuid.UUID, keys map[string]bool, in []api.LineInput) ([]resolved, int64, error) {
	if len(in) > api.MaxLines {
		return nil, 0, api.ErrInvalidOrder.WithDetail("Satu pembelian paling banyak %d barang.", api.MaxLines)
	}
	out := make([]resolved, 0, len(in))
	seen := map[string]bool{}
	var total int64
	for i, l := range in {
		qty, err := parseQty(l.Qty)
		if err != nil {
			return nil, 0, api.ErrInvalidOrder.WithDetail("Baris %d: %s.", i+1, err.Error())
		}
		if l.UnitCost < 0 || l.UnitCost > api.MaxUnitCost {
			return nil, 0, api.ErrInvalidOrder.WithDetail("Baris %d: harga satuan harus antara 0 dan %d.", i+1, api.MaxUnitCost)
		}
		if l.ItemID == uuid.Nil || seen[l.Kind+l.ItemID.String()] {
			return nil, 0, api.ErrInvalidOrder.WithDetail("Baris %d: barang kosong atau dobel.", i+1)
		}
		seen[l.Kind+l.ItemID.String()] = true
		it, err := s.itemOf(ctx, tx, q, businessID, keys, l.Kind, l.ItemID)
		if err != nil {
			return nil, 0, err
		}
		if l.Kind == api.KindIngredient && qty%1000 != 0 {
			return nil, 0, api.ErrInvalidOrder.WithDetail("Baris %d: jumlah bahan baku harus bilangan bulat.", i+1)
		}
		id := l.ID
		if id == uuid.Nil {
			id = uuid.Must(uuid.NewV7())
		}
		out = append(out, resolved{ID: id, Kind: l.Kind, ItemID: l.ItemID, Name: it.Name, Unit: it.Unit, Qty: qty, UnitCost: l.UnitCost})
		total += lineTotal(l.UnitCost, qty)
	}
	return out, total, nil
}

func (s *Service) itemOf(ctx context.Context, tx pgx.Tx, q *store.Queries, businessID uuid.UUID, keys map[string]bool, kind string, id uuid.UUID) (item, error) {
	switch kind {
	case api.KindVariant:
		v, err := q.VariantForPurchase(ctx, store.VariantForPurchaseParams{BusinessID: businessID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && v.Archived) {
			return item{}, api.ErrItemUnknown
		}
		if err != nil {
			return item{}, fmt.Errorf("purchasing: variant %s: %w", id, err)
		}
		if !v.TrackStock {
			return item{}, api.ErrItemNotTracked.WithDetail("Nyalakan lacak stok produk %s dulu.", v.ProductName)
		}
		name := v.ProductName
		if v.VariantName != "" {
			name += " - " + v.VariantName
		}
		return item{Name: name}, nil
	case api.KindIngredient:
		if s.ingredients == nil || !keys[api.RecipesKey] {
			return item{}, api.ErrIngredientsOff
		}
		info, err := s.ingredients.Info(ctx, tx, businessID, id)
		if err != nil {
			return item{}, api.ErrItemUnknown
		}
		if info.Archived {
			return item{}, api.ErrItemUnknown
		}
		return item{Name: info.Name, Unit: info.Unit}, nil
	}
	return item{}, api.ErrInvalidOrder.WithDetail("Jenis barang harus variant atau ingredient.")
}

// checkHeader validates the supplier and outlet of a draft inside the transaction.
func checkHeader(ctx context.Context, q *store.Queries, businessID uuid.UUID, in api.OrderInput, outlets []uuid.UUID) error {
	if in.SupplierID == uuid.Nil || in.OutletID == uuid.Nil {
		return api.ErrInvalidOrder.WithDetail("Supplier dan outlet wajib.")
	}
	if _, ok := textOK(in.Note, 200); !ok {
		return api.ErrInvalidOrder.WithDetail("Catatan paling banyak 200 karakter.")
	}
	sup, err := q.GetSupplier(ctx, store.GetSupplierParams{BusinessID: businessID, ID: in.SupplierID})
	if errors.Is(err, pgx.ErrNoRows) {
		return api.ErrInvalidOrder.WithDetail("Supplier tidak ditemukan.")
	}
	if err != nil {
		return fmt.Errorf("purchasing: supplier %s: %w", in.SupplierID, err)
	}
	if sup.ArchivedAt != nil {
		return api.ErrSupplierArchived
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

func storeLines(ctx context.Context, q *store.Queries, businessID, orderID uuid.UUID, lines []resolved) error {
	for i, l := range lines {
		if err := q.InsertOrderLine(ctx, store.InsertOrderLineParams{
			ID: l.ID, BusinessID: businessID, OrderID: orderID, Position: int32(i), ItemKind: l.Kind, ItemID: l.ItemID,
			Name: l.Name, Unit: l.Unit, Qty: l.Qty, UnitCost: l.UnitCost,
		}); err != nil {
			return fmt.Errorf("purchasing: order line: %w", err)
		}
	}
	return nil
}

// loadOrder reads one order with its lines and receipts. An order outside the scope is not found.
func loadOrder(ctx context.Context, q *store.Queries, businessID, id uuid.UUID, outlets []uuid.UUID) (api.Order, error) {
	all, list := scopeArgs(outlets)
	rows, err := q.OrderHeaders(ctx, store.OrderHeadersParams{
		BusinessID: businessID, AllOutlets: all, Outlets: list, ID: nullID(id), RowLimit: 1,
	})
	if err != nil {
		return api.Order{}, fmt.Errorf("purchasing: order %s: %w", id, err)
	}
	if len(rows) == 0 {
		return api.Order{}, api.ErrNotFound
	}
	o := orderOf(rows[0])
	lines, err := q.OrderLines(ctx, store.OrderLinesParams{BusinessID: businessID, OrderID: id})
	if err != nil {
		return api.Order{}, fmt.Errorf("purchasing: order lines %s: %w", id, err)
	}
	o.Lines = make([]api.OrderLine, 0, len(lines))
	for _, l := range lines {
		o.Lines = append(o.Lines, api.OrderLine{
			ID: l.ID, Kind: l.ItemKind, ItemID: l.ItemID, Name: l.Name, Unit: l.Unit, Qty: formatQty(l.Qty),
			Received: formatQty(l.Received), UnitCost: l.UnitCost, LineTotal: lineTotal(l.UnitCost, l.Qty),
		})
	}
	recs, err := q.ReceiptsOfOrder(ctx, store.ReceiptsOfOrderParams{BusinessID: businessID, OrderID: id})
	if err != nil {
		return api.Order{}, fmt.Errorf("purchasing: receipts of %s: %w", id, err)
	}
	o.Receipts = make([]api.Receipt, 0, len(recs))
	for _, r := range recs {
		rl, err := q.ReceiptLines(ctx, store.ReceiptLinesParams{BusinessID: businessID, ReceiptID: r.ID})
		if err != nil {
			return api.Order{}, fmt.Errorf("purchasing: receipt lines %s: %w", r.ID, err)
		}
		rec := api.Receipt{
			ID: r.ID, Number: r.Number, OrderID: r.OrderID, Total: r.Total, CostUpdated: r.CostUpdated, Note: r.Note.String,
			ReceivedAt: r.ReceivedAt, BillID: r.BillID, DueDate: r.BillDueDate, Lines: make([]api.ReceiptLine, 0, len(rl)),
		}
		for _, l := range rl {
			rec.Lines = append(rec.Lines, api.ReceiptLine{
				ID: l.ID, OrderLineID: l.OrderLineID, Kind: l.ItemKind, ItemID: l.ItemID, Name: l.Name, Qty: formatQty(l.Qty),
				UnitCost: l.UnitCost, LineTotal: l.LineTotal,
			})
		}
		o.Receipts = append(o.Receipts, rec)
	}
	return o, nil
}

func orderOf(h store.OrderHeadersRow) api.Order {
	return api.Order{
		ID: h.ID, Number: h.Number, Status: h.Status, SupplierID: h.SupplierID, SupplierName: h.SupplierName,
		OutletID: h.OutletID, OutletName: h.OutletName, ExpectedDate: h.ExpectedDate, Note: h.Note.String, Total: h.Total,
		LineCount: int(h.LineCount), CreatedAt: h.CreatedAt, OrderedAt: h.OrderedAt, ClosedAt: h.ClosedAt, CancelledAt: h.CancelledAt,
	}
}

// lockOrder locks an order for a change; one outside the scope is not found.
func lockOrder(ctx context.Context, q *store.Queries, businessID, id uuid.UUID, outlets []uuid.UUID) (store.PurchaseOrder, error) {
	o, err := q.GetOrderForUpdate(ctx, store.GetOrderForUpdateParams{BusinessID: businessID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !inScope(outlets, o.OutletID)) {
		return o, api.ErrNotFound
	}
	if err != nil {
		return o, fmt.Errorf("purchasing: lock order %s: %w", id, err)
	}
	return o, nil
}

// CreateOrder implements api.Service: a new draft. The same id sent again returns the stored order.
func (s *Service) CreateOrder(ctx context.Context, businessID uuid.UUID, in api.OrderInput, outlets []uuid.UUID, by api.Actor) (api.Order, error) {
	if in.ID == uuid.Nil {
		return api.Order{}, api.ErrInvalidOrder.WithDetail("id wajib.")
	}
	var out api.Order
	err := s.write(ctx, businessID, func(tx pgx.Tx, q *store.Queries, keys map[string]bool) error {
		var err error
		out, err = s.createOrderTx(ctx, tx, q, keys, businessID, in, outlets, by)
		return err
	})
	return out, err
}

// createOrderTx is CreateOrder inside the caller's transaction (the invoice scan makes its draft with it).
func (s *Service) createOrderTx(ctx context.Context, tx pgx.Tx, q *store.Queries, keys map[string]bool, businessID uuid.UUID,
	in api.OrderInput, outlets []uuid.UUID, by api.Actor) (api.Order, error) {
	if _, err := lockOrder(ctx, q, businessID, in.ID, nil); err == nil {
		out, lerr := loadOrder(ctx, q, businessID, in.ID, outlets)
		if lerr != nil {
			return api.Order{}, api.ErrOrderIDTaken
		}
		return out, nil
	} else if !errors.Is(err, api.ErrNotFound) {
		return api.Order{}, err
	}
	if err := checkHeader(ctx, q, businessID, in, outlets); err != nil {
		return api.Order{}, err
	}
	lines, total, err := s.resolveLines(ctx, tx, q, businessID, keys, in.Lines)
	if err != nil {
		return api.Order{}, err
	}
	number, err := nextNumber(ctx, q, businessID, "PO")
	if err != nil {
		return api.Order{}, err
	}
	if _, err := q.InsertOrder(ctx, store.InsertOrderParams{
		ID: in.ID, BusinessID: businessID, Number: number, SupplierID: in.SupplierID, OutletID: in.OutletID,
		ExpectedDate: in.ExpectedDate, Note: text(trim(in.Note)), Total: total, CreatedBy: by.MembershipID,
	}); errors.Is(err, pgx.ErrNoRows) { // the id belongs to another business
		return api.Order{}, api.ErrOrderIDTaken
	} else if err != nil {
		return api.Order{}, fmt.Errorf("purchasing: insert order: %w", err)
	}
	if err := storeLines(ctx, q, businessID, in.ID, lines); err != nil {
		return api.Order{}, err
	}
	return loadOrder(ctx, q, businessID, in.ID, outlets)
}

// Orders implements api.Service.
func (s *Service) Orders(ctx context.Context, businessID uuid.UUID, f api.OrderFilter) ([]api.Order, error) {
	out := []api.Order{}
	err := s.read(ctx, businessID, func(_ pgx.Tx, q *store.Queries, _ map[string]bool) error {
		all, list := scopeArgs(f.Outlets)
		arg := store.OrderHeadersParams{
			BusinessID: businessID, AllOutlets: all, Outlets: list, Status: f.Status, RowLimit: limitOf(f.Limit), RowOffset: offsetOf(f.Offset),
		}
		if f.SupplierID != nil {
			arg.SupplierID = nullID(*f.SupplierID)
		}
		rows, err := q.OrderHeaders(ctx, arg)
		if err != nil {
			return fmt.Errorf("purchasing: list orders: %w", err)
		}
		for _, h := range rows {
			out = append(out, orderOf(h))
		}
		return nil
	})
	return out, err
}

// Order implements api.Service.
func (s *Service) Order(ctx context.Context, businessID, id uuid.UUID, outlets []uuid.UUID) (api.Order, error) {
	var out api.Order
	err := s.read(ctx, businessID, func(_ pgx.Tx, q *store.Queries, _ map[string]bool) error {
		var err error
		out, err = loadOrder(ctx, q, businessID, id, outlets)
		return err
	})
	return out, err
}

// SetOrder implements api.Service: replaces supplier, outlet, date, note and all lines of a draft.
func (s *Service) SetOrder(ctx context.Context, businessID, id uuid.UUID, in api.OrderInput, outlets []uuid.UUID) (api.Order, error) {
	var out api.Order
	err := s.write(ctx, businessID, func(tx pgx.Tx, q *store.Queries, keys map[string]bool) error {
		o, err := lockOrder(ctx, q, businessID, id, outlets)
		if err != nil {
			return err
		}
		if o.Status != api.StatusDraft {
			return api.ErrOrderNotDraft
		}
		if err := checkHeader(ctx, q, businessID, in, outlets); err != nil {
			return err
		}
		lines, total, err := s.resolveLines(ctx, tx, q, businessID, keys, in.Lines)
		if err != nil {
			return err
		}
		if err := q.DeleteOrderLines(ctx, store.DeleteOrderLinesParams{BusinessID: businessID, OrderID: id}); err != nil {
			return fmt.Errorf("purchasing: clear lines %s: %w", id, err)
		}
		if err := storeLines(ctx, q, businessID, id, lines); err != nil {
			return err
		}
		if err := q.UpdateOrderDraft(ctx, store.UpdateOrderDraftParams{
			BusinessID: businessID, ID: id, SupplierID: in.SupplierID, OutletID: in.OutletID, ExpectedDate: in.ExpectedDate,
			Note: text(trim(in.Note)), Total: total,
		}); err != nil {
			return fmt.Errorf("purchasing: update order %s: %w", id, err)
		}
		out, err = loadOrder(ctx, q, businessID, id, outlets)
		return err
	})
	return out, err
}

// PlaceOrder implements api.Service: draft -> ordered. An order that is ordered already answers as it is.
func (s *Service) PlaceOrder(ctx context.Context, businessID, id uuid.UUID, outlets []uuid.UUID) (api.Order, error) {
	return s.transition(ctx, businessID, id, outlets, func(ctx context.Context, q *store.Queries, o store.PurchaseOrder) (string, error) {
		switch o.Status {
		case api.StatusOrdered:
			return "", nil
		case api.StatusDraft:
			n, err := q.OrderOutstanding(ctx, store.OrderOutstandingParams{BusinessID: businessID, OrderID: id})
			if err != nil {
				return "", fmt.Errorf("purchasing: order lines of %s: %w", id, err)
			}
			if n == 0 {
				return "", api.ErrOrderEmpty
			}
			sup, err := q.GetSupplier(ctx, store.GetSupplierParams{BusinessID: businessID, ID: o.SupplierID})
			if err != nil {
				return "", fmt.Errorf("purchasing: supplier %s: %w", o.SupplierID, err)
			}
			if sup.ArchivedAt != nil {
				return "", api.ErrSupplierArchived
			}
			return api.StatusOrdered, nil
		}
		return "", api.ErrOrderNotDraft
	})
}

// CancelOrder implements api.Service: only before anything was received. A cancelled order answers as it is.
func (s *Service) CancelOrder(ctx context.Context, businessID, id uuid.UUID, outlets []uuid.UUID) (api.Order, error) {
	return s.transition(ctx, businessID, id, outlets, func(ctx context.Context, q *store.Queries, o store.PurchaseOrder) (string, error) {
		switch o.Status {
		case api.StatusCancelled:
			return "", nil
		case api.StatusDraft, api.StatusOrdered:
			got, err := q.OrderReceivedAny(ctx, store.OrderReceivedAnyParams{BusinessID: businessID, OrderID: id})
			if err != nil {
				return "", fmt.Errorf("purchasing: receipts of %s: %w", id, err)
			}
			if got {
				return "", api.ErrOrderNotCancel
			}
			return api.StatusCancelled, nil
		}
		return "", api.ErrOrderNotCancel
	})
}

// CloseOrder implements api.Service: no more goods are expected. Allowed once something was received.
func (s *Service) CloseOrder(ctx context.Context, businessID, id uuid.UUID, outlets []uuid.UUID) (api.Order, error) {
	return s.transition(ctx, businessID, id, outlets, func(_ context.Context, _ *store.Queries, o store.PurchaseOrder) (string, error) {
		switch o.Status {
		case api.StatusClosed:
			return "", nil
		case api.StatusPartial, api.StatusReceived:
			return api.StatusClosed, nil
		}
		return "", api.ErrOrderNotClosable
	})
}

// transition locks an order and moves it to the status decide returns ("" keeps it as it is).
func (s *Service) transition(ctx context.Context, businessID, id uuid.UUID, outlets []uuid.UUID,
	decide func(context.Context, *store.Queries, store.PurchaseOrder) (string, error)) (api.Order, error) {
	var out api.Order
	err := s.write(ctx, businessID, func(_ pgx.Tx, q *store.Queries, _ map[string]bool) error {
		o, err := lockOrder(ctx, q, businessID, id, outlets)
		if err != nil {
			return err
		}
		next, err := decide(ctx, q, o)
		if err != nil {
			return err
		}
		if next != "" {
			if err := q.SetOrderStatus(ctx, store.SetOrderStatusParams{BusinessID: businessID, ID: id, Status: next}); err != nil {
				return fmt.Errorf("purchasing: order %s to %s: %w", id, next, err)
			}
		}
		out, err = loadOrder(ctx, q, businessID, id, outlets)
		return err
	})
	return out, err
}

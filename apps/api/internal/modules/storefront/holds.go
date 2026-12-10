package storefront

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	stockapi "pos/api/internal/core/stock/api"
	"pos/api/internal/modules/storefront/api"
	"pos/api/internal/modules/storefront/store"
)

// Stock reservation (docs/specs/modules/sales-storefront.md "Cadangan stok"). An order holds its quantities from the moment it is
// placed until it ends (cancelled, rejected, expired, returned, completed) or its bill at the till is closed. What a buyer
// can still order is the stock on hand less the holds of other orders; the check and the insert of the holds run under an
// advisory lock per variant, so two buyers of the last unit are served one after the other, never both.

type holdLine struct {
	variant uuid.UUID
	product uuid.UUID // the product of the variant; a bundle is held through its components
	qty     int
}

// holdExpiry is when a hold lapses if nobody acts: a QRIS order with its payment window, any other with HoldWindow.
func (s *Service) holdExpiry(payMethod string) time.Time {
	if payMethod == api.PayQRIS {
		return s.now().Add(api.PaymentWindow)
	}
	return s.now().Add(api.HoldWindow)
}

// lockAndCheck takes the variant locks (in id order, so no two carts wait on each other in a cycle) and refuses when any
// line asks for more than what is left after the holds of other orders.
func (s *Service) lockAndCheck(ctx context.Context, q *store.Queries, businessID, outletID uuid.UUID, lines []holdLine) error {
	sorted := slices.Clone(lines)
	slices.SortFunc(sorted, func(a, b holdLine) int { return slices.Compare(a.variant[:], b.variant[:]) })
	ids := make([]uuid.UUID, 0, len(sorted))
	for _, l := range sorted {
		if err := q.LockVariantStock(ctx, businessID.String()+":"+l.variant.String()); err != nil {
			return err
		}
		ids = append(ids, l.variant)
	}
	rows, err := q.StockLeft(ctx, store.StockLeftParams{BusinessID: businessID, OutletID: outletID, Ids: ids, Now: s.now()})
	if err != nil {
		return err
	}
	left := make(map[uuid.UUID]store.StockLeftRow, len(rows))
	for _, r := range rows {
		left[r.ID] = r
	}
	for _, l := range sorted {
		r, ok := left[l.variant]
		if !ok || r.Gone {
			return api.ErrUnknownItem.WithDetail("Produk tidak tersedia.")
		}
		if r.OnHand < int64(l.qty) {
			return api.ErrSoldOut.WithDetail("%s tidak cukup stoknya.", r.ProductName)
		}
	}
	return nil
}

// reserve holds the lines of a new order. The caller runs it in the transaction that inserted the order, so a refusal
// (ErrSoldOut) rolls the order back with it.
func (s *Service) reserve(ctx context.Context, tx pgx.Tx, q *store.Queries, businessID, outletID, orderID uuid.UUID, payMethod string, lines []holdLine) error {
	lines, err := s.withBundleComponents(ctx, tx, businessID, lines)
	if err != nil {
		return err
	}
	if err := s.lockAndCheck(ctx, q, businessID, outletID, lines); err != nil {
		return err
	}
	exp := s.holdExpiry(payMethod)
	for _, l := range lines {
		if err := q.InsertHold(ctx, store.InsertHoldParams{BusinessID: businessID, OrderID: orderID, VariantID: l.variant,
			OutletID: outletID, Qty: int32(l.qty), ExpiresAt: &exp}); err != nil {
			return err
		}
	}
	return nil
}

// withBundleComponents swaps each line of a bundle product for the components the bundle holds now (version-aware, from the
// bundles module), times the quantity ordered, so a bundle reserves what it will take from the stock when it is sold. The
// same variant from several lines (a component also ordered alone) is one hold: a hold is one row per order and variant.
// Without the resolver, or with the module off, lines pass as they are.
func (s *Service) withBundleComponents(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, lines []holdLine) ([]holdLine, error) {
	by := map[uuid.UUID][]stockapi.BundleComponent{}
	if s.bundles != nil {
		on, err := s.modules.ActiveKeys(ctx, tx)
		if err != nil {
			return nil, err
		}
		if on[stockapi.BundleKey] {
			ids := make([]uuid.UUID, 0, len(lines))
			for _, l := range lines {
				ids = append(ids, l.product)
			}
			if by, err = s.bundles(ctx, tx, businessID, ids, s.now()); err != nil {
				return nil, err
			}
		}
	}
	qty := map[uuid.UUID]int{}
	var order []uuid.UUID
	add := func(v uuid.UUID, n int) {
		if _, ok := qty[v]; !ok {
			order = append(order, v)
		}
		qty[v] += n
	}
	for _, l := range lines {
		if comps := by[l.product]; len(comps) > 0 {
			for _, c := range comps {
				add(c.VariantID, int(c.Qty)*l.qty)
			}
			continue
		}
		add(l.variant, l.qty)
	}
	out := make([]holdLine, 0, len(order))
	for _, v := range order {
		out = append(out, holdLine{variant: v, qty: qty[v]})
	}
	return out, nil
}

// confirmHold ends the expiry of an order the owner accepted. A hold that already lapsed (the owner was slow) is taken again
// when the stock is still there, and ErrSoldOut when it is not: the owner then cancels instead of promising what is gone.
func (s *Service) confirmHold(ctx context.Context, q *store.Queries, businessID, outletID, orderID uuid.UUID) error {
	holds, err := q.HoldsOfOrder(ctx, store.HoldsOfOrderParams{BusinessID: businessID, OrderID: orderID})
	if err != nil {
		return err
	}
	var lapsed []holdLine
	for _, h := range holds {
		if h.ReleasedAt != nil {
			return nil // released earlier: nothing to keep
		}
		if h.ExpiresAt != nil && !h.ExpiresAt.After(s.now()) {
			lapsed = append(lapsed, holdLine{variant: h.VariantID, qty: int(h.Qty)})
		}
	}
	if len(lapsed) > 0 {
		if err := s.lockAndCheck(ctx, q, businessID, outletID, lapsed); err != nil {
			return err
		}
	}
	return q.SetHoldExpiry(ctx, store.SetHoldExpiryParams{BusinessID: businessID, OrderID: orderID})
}

// ExpireJob and ExpireEvery name the job that settles lapsed holds for every business, so the order status and released_at are
// right without anyone opening the page (the page and a new order still run it too). A hold counts only while it has not
// lapsed, so the job changes no availability.
const (
	ExpireJob   = "storefront.expire_holds"
	ExpireEvery = time.Minute
)

// ExpireAll runs expireHolds for every business (the module being off ends the run of that business quietly).
func (s *Service) ExpireAll(ctx context.Context) error {
	var ids []uuid.UUID
	if err := s.run.ScanBusinessesTx(ctx, func(ctx context.Context, tx pgx.Tx) (err error) {
		ids, err = store.New(tx).ScanBusinessIDs(ctx)
		return err
	}); err != nil {
		return err
	}
	for _, biz := range ids {
		s.expireHolds(ctx, biz)
	}
	return nil
}

// expireHolds ends the orders that wait for the owner (cash on delivery, transfer) whose hold lapsed: cancelled with a note,
// stock free. Availability already ignores a lapsed hold; this only settles the order (run by ExpireJob, and when someone looks).
func (s *Service) expireHolds(ctx context.Context, businessID uuid.UUID) {
	var rows []store.ExpiredHoldOrdersRow
	if err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) (err error) {
		rows, err = q.ExpiredHoldOrders(ctx, store.ExpiredHoldOrdersParams{BusinessID: businessID, Now: s.now()})
		return err
	}); err != nil || len(rows) == 0 {
		return
	}
	for _, r := range rows {
		_ = s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
			o, err := q.LockOrder(ctx, store.LockOrderParams{BusinessID: businessID, ID: r.ID})
			if err != nil || o.Status != api.StatusAwaitingPayment {
				return err
			}
			if _, err := q.SetOrderStatus(ctx, store.SetOrderStatusParams{BusinessID: businessID, ID: r.ID, Status: api.StatusCancelled, FromStatus: o.Status}); err != nil {
				return err
			}
			if err := q.ReleaseHolds(ctx, store.ReleaseHoldsParams{BusinessID: businessID, OrderID: r.ID}); err != nil {
				return err
			}
			return addEvent(ctx, q, businessID, r.ID, "status", o.Status, api.StatusCancelled, "Kedaluwarsa: tidak dikonfirmasi tepat waktu", uuid.Nil)
		})
	}
}

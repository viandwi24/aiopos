package reports

// The five standard reports (CORE-31) and the owner summary (CORE-32). Each runs in one tenant read
// transaction and counts the same orders as SalesSummary (see queries/reports/standard.sql).

import (
	"context"
	"fmt"
	"math/big"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/reports/api"
	"pos/api/internal/core/reports/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/tenant"
)

// window is a range of local days resolved in the business time zone.
type window struct {
	tz       string
	loc      *time.Location
	from, to time.Time // UTC, [from, to)
}

// inRange runs fn in a read transaction over the local days first..last and fills the header
// (devices that may still hold sales of the range included).
func (s *Service) inRange(ctx context.Context, businessID uuid.UUID, first, last string, outlets []uuid.UUID,
	fn func(ctx context.Context, q *store.Queries, w window) error,
) (api.Header, error) {
	ctx = tenant.WithBusiness(ctx, businessID)
	h := api.Header{From: first, To: last}
	err := s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		w, err := s.window(ctx, tx, first, last)
		if err != nil {
			return err
		}
		h.Timezone = w.tz
		if s.plans != nil && ctx.Value(historyExempt{}) == nil {
			if err := s.plans.CheckReportFrom(ctx, tx, businessID, w.from); err != nil {
				return err
			}
		}
		q := store.New(tx)
		if h.DevicesNotSynced, err = s.notSyncedDevices(ctx, q, businessID, w.to, outlets); err != nil {
			return err
		}
		return fn(ctx, q, w)
	})
	return h, err
}

func (s *Service) window(ctx context.Context, tx pgx.Tx, first, last string) (window, error) {
	tz, err := s.business.Timezone(ctx, tx)
	if err != nil {
		return window{}, err
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return window{}, fmt.Errorf("business time zone %q: %w", tz, err)
	}
	from, to, err := dayRange(first, last, loc)
	if err != nil {
		return window{}, apperr.ErrBadRequest.WithDetail("%s", err.Error())
	}
	return window{tz: tz, loc: loc, from: from, to: to}, nil
}

func (s *Service) notSyncedDevices(ctx context.Context, q *store.Queries, businessID uuid.UUID, to time.Time, outlets []uuid.UUID) ([]string, error) {
	devs, err := q.DevicesNotSynced(ctx, store.DevicesNotSyncedParams{
		BusinessID: businessID, StaleBefore: s.now().Add(-s.notSynced), ToTs: to, OutletIds: outlets,
	})
	if err != nil {
		return nil, fmt.Errorf("devices not synced: %w", err)
	}
	out := make([]string, 0, len(devs))
	for _, d := range devs {
		out = append(out, d.OutletCode+"-"+d.DeviceCode)
	}
	return out, nil
}

// productRows reads the per-variant rows and sums them per category and in total.
func productRows(ctx context.Context, q *store.Queries, businessID uuid.UUID, w window, outlets []uuid.UUID, showProfit bool) (variants, categories []api.ProductRow, totals api.ProductRow, err error) {
	rows, err := q.ProductSales(ctx, store.ProductSalesParams{BusinessID: businessID, FromTs: &w.from, ToTs: &w.to, OutletIds: outlets})
	if err != nil {
		return nil, nil, totals, fmt.Errorf("product sales: %w", err)
	}
	variants = make([]api.ProductRow, 0, len(rows))
	byCat := map[uuid.UUID]*api.ProductRow{}
	var catOrder []uuid.UUID
	totals = api.ProductRow{Qty: "0", RefundedQty: "0"}
	for _, r := range rows {
		row := api.ProductRow{
			VariantID: r.VariantID, ProductID: r.ProductID, ProductName: r.ProductName, VariantName: r.VariantName,
			SKU: r.Sku, CategoryName: r.CategoryName, Qty: r.Qty, RefundedQty: r.RefundedQty,
			GrossSales: r.GrossSales, Discounts: r.Discounts, Refunds: r.Refunds, TaxInsidePrice: r.TaxInsidePrice,
			NetSales:         r.GrossSales - r.Discounts - r.Refunds - r.TaxInsidePrice,
			LinesWithoutCost: r.LinesWithoutCost,
		}
		if r.CategoryID.Valid {
			id := r.CategoryID.UUID
			row.CategoryID = &id
		}
		if showProfit && r.HasCost {
			p := r.GrossProfit
			row.GrossProfit = &p
		}
		variants = append(variants, row)

		key := uuid.Nil
		if row.CategoryID != nil {
			key = *row.CategoryID
		}
		c, ok := byCat[key]
		if !ok {
			c = &api.ProductRow{CategoryID: row.CategoryID, CategoryName: row.CategoryName, Qty: "0", RefundedQty: "0"}
			byCat[key] = c
			catOrder = append(catOrder, key)
		}
		addProduct(c, row)
		addProduct(&totals, row)
	}
	categories = make([]api.ProductRow, 0, len(catOrder))
	for _, k := range catOrder {
		categories = append(categories, *byCat[k])
	}
	sort.SliceStable(categories, func(i, j int) bool { return categories[i].NetSales > categories[j].NetSales })
	return variants, categories, totals, nil
}

func addProduct(dst *api.ProductRow, r api.ProductRow) {
	dst.Qty = addDecimal(dst.Qty, r.Qty)
	dst.RefundedQty = addDecimal(dst.RefundedQty, r.RefundedQty)
	dst.GrossSales += r.GrossSales
	dst.Discounts += r.Discounts
	dst.Refunds += r.Refunds
	dst.TaxInsidePrice += r.TaxInsidePrice
	dst.NetSales += r.NetSales
	dst.LinesWithoutCost += r.LinesWithoutCost
	if r.GrossProfit != nil {
		p := *r.GrossProfit
		if dst.GrossProfit != nil {
			p += *dst.GrossProfit
		}
		dst.GrossProfit = &p
	}
}

// addDecimal adds two decimal strings exactly (quantities have at most three places).
func addDecimal(a, b string) string {
	x, ok1 := new(big.Rat).SetString(a)
	y, ok2 := new(big.Rat).SetString(b)
	if !ok1 || !ok2 {
		return a
	}
	return trimDecimal(x.Add(x, y).FloatString(3))
}

func trimDecimal(s string) string {
	for len(s) > 0 && s[len(s)-1] == '0' && strings.Contains(s, ".") {
		s = s[:len(s)-1]
	}
	if len(s) > 0 && s[len(s)-1] == '.' {
		s = s[:len(s)-1]
	}
	return s
}

// SalesByProduct implements api.Standard.
func (s *Service) SalesByProduct(ctx context.Context, businessID uuid.UUID, sq api.SalesQuery) (api.ProductReport, error) {
	var out api.ProductReport
	h, err := s.inRange(ctx, businessID, sq.From, sq.To, sq.Outlets, func(ctx context.Context, q *store.Queries, w window) error {
		var err error
		out.Variants, out.Categories, out.Totals, err = productRows(ctx, q, businessID, w, sq.Outlets, sq.ShowProfit)
		return err
	})
	out.Header = h
	return out, err
}

// PaymentMethods implements api.Standard.
func (s *Service) PaymentMethods(ctx context.Context, businessID uuid.UUID, sq api.SalesQuery) (api.PaymentReport, error) {
	var out api.PaymentReport
	h, err := s.inRange(ctx, businessID, sq.From, sq.To, sq.Outlets, func(ctx context.Context, q *store.Queries, w window) error {
		rows, err := q.PaymentMethodTotals(ctx, store.PaymentMethodTotalsParams{BusinessID: businessID, FromTs: &w.from, ToTs: &w.to, OutletIds: sq.Outlets})
		if err != nil {
			return fmt.Errorf("payment methods: %w", err)
		}
		out.Methods = make([]api.MethodRow, 0, len(rows))
		for _, r := range rows {
			m := api.MethodRow{
				MethodCode: r.MethodCode, Name: r.Name, Kind: r.Kind, PaymentCount: r.PaymentCount, Amount: r.Amount,
				RefundCount: r.RefundCount, Refunded: r.Refunded, Net: r.Amount - r.Refunded,
				CollectedCount: r.CollectedCount, Collected: r.Collected,
			}
			out.Methods = append(out.Methods, m)
			t := &out.Totals
			t.PaymentCount += m.PaymentCount
			t.Amount += m.Amount
			t.RefundCount += m.RefundCount
			t.Refunded += m.Refunded
			t.Net += m.Net
			t.CollectedCount += m.CollectedCount
			t.Collected += m.Collected
		}
		return nil
	})
	out.Header = h
	return out, err
}

// ShiftsCashiers implements api.Standard.
func (s *Service) ShiftsCashiers(ctx context.Context, businessID uuid.UUID, sq api.SalesQuery) (api.ShiftCashierReport, error) {
	var out api.ShiftCashierReport
	h, err := s.inRange(ctx, businessID, sq.From, sq.To, sq.Outlets, func(ctx context.Context, q *store.Queries, w window) error {
		shifts, err := q.ShiftReport(ctx, store.ShiftReportParams{BusinessID: businessID, FromTs: w.from, ToTs: w.to, OutletIds: sq.Outlets})
		if err != nil {
			return fmt.Errorf("shift report: %w", err)
		}
		out.Shifts = make([]api.ShiftRow, 0, len(shifts))
		for _, r := range shifts {
			row := api.ShiftRow{
				ShiftID: r.ID, OutletID: r.OutletID, OutletName: r.OutletName, DeviceCode: r.DeviceCode, Status: r.Status,
				OpenedByName: r.OpenedByName, ClosedByName: textPtr(r.ClosedByName), OpenedAt: r.OpenedAt, ClosedAt: r.ClosedAt,
				OpeningCash: r.OpeningCash, CountedCash: int8Ptr(r.CountedCash), OrderCount: r.OrderCount, SalesTotal: r.SalesTotal,
			}
			if sq.ShowExpected {
				row.ExpectedCash, row.Variance = int8Ptr(r.ExpectedCash), int8Ptr(r.Variance)
			}
			out.Shifts = append(out.Shifts, row)
		}
		cashiers, err := q.CashierReport(ctx, store.CashierReportParams{BusinessID: businessID, FromTs: &w.from, ToTs: &w.to, OutletIds: sq.Outlets})
		if err != nil {
			return fmt.Errorf("cashier report: %w", err)
		}
		out.Cashiers = make([]api.CashierRow, 0, len(cashiers))
		for _, r := range cashiers {
			c := api.CashierRow{
				MemberID: r.MemberID, Name: r.Name, OrderCount: r.OrderCount, TotalSales: r.TotalSales,
				VoidCount: r.VoidCount, VoidedLines: r.VoidedLines, VoidAmount: r.VoidAmount,
				RefundCount: r.RefundCount, RefundAmount: r.RefundAmount,
			}
			out.Cashiers = append(out.Cashiers, c)
			t := &out.Totals
			t.OrderCount += c.OrderCount
			t.TotalSales += c.TotalSales
			t.VoidCount += c.VoidCount
			t.VoidedLines += c.VoidedLines
			t.VoidAmount += c.VoidAmount
			t.RefundCount += c.RefundCount
			t.RefundAmount += c.RefundAmount
		}
		return nil
	})
	out.Header = h
	return out, err
}

// Receivables implements api.Standard.
func (s *Service) Receivables(ctx context.Context, businessID uuid.UUID, sq api.SalesQuery) (api.ReceivableReport, error) {
	var out api.ReceivableReport
	h, err := s.inRange(ctx, businessID, sq.From, sq.To, sq.Outlets, func(ctx context.Context, q *store.Queries, w window) error {
		today := localDay(s.now(), w.loc)
		out.AsOf = today.Format("2006-01-02")
		rows, err := q.ReceivableReport(ctx, store.ReceivableReportParams{
			Today: pgtype.Date{Time: today, Valid: true}, BusinessID: businessID, FromTs: w.from, ToTs: w.to, OutletIds: sq.Outlets,
		})
		if err != nil {
			return fmt.Errorf("receivable report: %w", err)
		}
		out.Customers = make([]api.ReceivableRow, 0, len(rows))
		t := &out.Totals
		for _, r := range rows {
			c := api.ReceivableRow{
				CustomerID: r.CustomerID, Name: r.Name, ReceivableCount: r.ReceivableCount, Total: r.Total, Paid: r.Paid,
				WrittenOff: r.WrittenOff, Outstanding: r.Outstanding, Overdue: r.Overdue, NextDueDate: datePtr(r.NextDueDate),
			}
			if r.OldestOverdue.Valid {
				c.DaysOverdue = daysBetween(r.OldestOverdue.Time, today)
			}
			out.Customers = append(out.Customers, c)
			t.ReceivableCount += c.ReceivableCount
			t.Total += c.Total
			t.Paid += c.Paid
			t.WrittenOff += c.WrittenOff
			t.Outstanding += c.Outstanding
			t.Overdue += c.Overdue
			t.DaysOverdue = max(t.DaysOverdue, c.DaysOverdue)
			if c.NextDueDate != nil && (t.NextDueDate == nil || *c.NextDueDate < *t.NextDueDate) {
				d := *c.NextDueDate
				t.NextDueDate = &d
			}
		}
		return nil
	})
	out.Header = h
	return out, err
}

// Owner summary sizes (CORE-32): five best sellers, ten low-stock variants.
const (
	ownerTopProducts = 5
	ownerLowStock    = 10
)

// OwnerSummary implements api.Standard.
func (s *Service) OwnerSummary(ctx context.Context, businessID uuid.UUID, oq api.OwnerQuery) (api.OwnerSummary, error) {
	ctx = tenant.WithBusiness(ctx, businessID)
	var out api.OwnerSummary
	if err := checkBasis(oq.Basis); err != nil {
		return out, err
	}
	err := s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		day := oq.Date
		if day == "" {
			tz, err := s.business.Timezone(ctx, tx)
			if err != nil {
				return err
			}
			loc, err := time.LoadLocation(tz)
			if err != nil {
				return fmt.Errorf("business time zone %q: %w", tz, err)
			}
			day = localDay(s.now(), loc).Format("2006-01-02")
		}
		w, err := s.window(ctx, tx, day, day)
		if err != nil {
			return err
		}
		out.Date, out.Timezone = day, w.tz
		out.Basis = api.BasisAccrual
		if oq.Basis == api.BasisCash {
			out.Basis = api.BasisCash
		}
		q := store.New(tx)

		figures := func(w window, date string) (api.DayFigures, []api.ProductRow, error) {
			r, err := q.SalesTotals(ctx, store.SalesTotalsParams{BusinessID: businessID, FromTs: &w.from, ToTs: &w.to, OutletIds: oq.Outlets})
			if err != nil {
				return api.DayFigures{}, nil, fmt.Errorf("sales totals: %w", err)
			}
			f := api.DayFigures{Date: date, OrderCount: r.OrderCount, NetSales: r.GrossSales - r.Discounts - r.Refunds - r.TaxInsidePrice}
			if oq.Basis == api.BasisCash {
				sold, collected, _, err := cashAdjust(ctx, q, businessID, w, oq.Outlets)
				if err != nil {
					return api.DayFigures{}, nil, err
				}
				f.NetSales += collected - sold
			}
			if f.OrderCount > 0 {
				f.AverageOrder = (f.NetSales + f.OrderCount/2) / f.OrderCount
			}
			variants, _, totals, err := productRows(ctx, q, businessID, w, oq.Outlets, oq.ShowProfit)
			if err != nil {
				return f, nil, err
			}
			f.GrossProfit = totals.GrossProfit
			return f, variants, nil
		}
		var variants []api.ProductRow
		if out.Today, variants, err = figures(w, day); err != nil {
			return err
		}
		lastDay := w.from.In(w.loc).AddDate(0, 0, -7).Format("2006-01-02")
		lw, err := s.window(ctx, tx, lastDay, lastDay)
		if err != nil {
			return err
		}
		if out.LastWeek, _, err = figures(lw, lastDay); err != nil {
			return err
		}
		if out.ByOutlet, err = ownerByOutlet(ctx, q, businessID, w, oq.Outlets); err != nil {
			return err
		}
		out.TopProducts = make([]api.TopProduct, 0, ownerTopProducts)
		for _, v := range variants { // already sorted by net sales, largest first
			if len(out.TopProducts) == ownerTopProducts {
				break
			}
			if v.NetSales <= 0 && v.Qty == "0" {
				continue
			}
			out.TopProducts = append(out.TopProducts, api.TopProduct{
				VariantID: v.VariantID, ProductName: v.ProductName, VariantName: v.VariantName, Qty: v.Qty, NetSales: v.NetSales,
			})
		}

		low, err := q.LowStock(ctx, store.LowStockParams{BusinessID: businessID, OutletIds: oq.Outlets, MaxRows: ownerLowStock})
		if err != nil {
			return fmt.Errorf("low stock: %w", err)
		}
		out.LowStock = make([]api.LowStockItem, 0, len(low))
		for _, l := range low {
			out.LowStock = append(out.LowStock, api.LowStockItem{
				VariantID: l.VariantID, OutletName: l.OutletName, ProductName: l.ProductName, VariantName: l.VariantName,
				OnHand: trimDecimal(l.OnHand), MinStock: trimDecimal(l.MinStock),
			})
		}

		due, err := q.ReceivablesDue(ctx, store.ReceivablesDueParams{
			BusinessID: businessID, Day: pgtype.Date{Time: w.from.In(w.loc), Valid: true}, OutletIds: oq.Outlets,
		})
		if err != nil {
			return fmt.Errorf("receivables due: %w", err)
		}
		out.ReceivablesDueCount, out.ReceivablesDue = due.N, due.Amount

		last, err := q.LastClosedShift(ctx, store.LastClosedShiftParams{BusinessID: businessID, OutletIds: oq.Outlets})
		if err != nil {
			return fmt.Errorf("last closed shift: %w", err)
		}
		if len(last) == 1 && last[0].ClosedAt != nil {
			l := last[0]
			out.LastClosedShift = &api.LastShift{ShiftID: l.ID, OutletName: l.OutletName, DeviceCode: l.DeviceCode, ClosedAt: *l.ClosedAt}
			if oq.ShowExpected {
				out.LastClosedShift.Variance = int8Ptr(l.Variance)
			}
		}

		devs, err := q.DeviceSync(ctx, store.DeviceSyncParams{BusinessID: businessID, OutletIds: oq.Outlets})
		if err != nil {
			return fmt.Errorf("device sync: %w", err)
		}
		staleBefore := s.now().Add(-s.notSynced)
		out.Devices = make([]api.DeviceSync, 0, len(devs))
		for _, d := range devs {
			out.Devices = append(out.Devices, api.DeviceSync{
				Code: d.OutletCode + "-" + d.DeviceCode, Name: d.Name, LastSyncAt: d.LastPushAt,
				Stale: d.LastPushAt == nil || d.LastPushAt.Before(staleBefore),
			})
		}
		out.DevicesNotSynced, err = s.notSyncedDevices(ctx, q, businessID, w.to, oq.Outlets)
		return err
	})
	return out, err
}

// localDay is midnight of t's day in loc.
func localDay(t time.Time, loc *time.Location) time.Time {
	l := t.In(loc)
	return time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, loc)
}

// daysBetween counts calendar days from a (a date) to b (a local midnight).
func daysBetween(a, b time.Time) int64 {
	da := time.Date(a.Year(), a.Month(), a.Day(), 0, 0, 0, 0, time.UTC)
	db := time.Date(b.Year(), b.Month(), b.Day(), 0, 0, 0, 0, time.UTC)
	return int64(db.Sub(da).Hours() / 24)
}

func textPtr(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	return &t.String
}

func int8Ptr(v pgtype.Int8) *int64 {
	if !v.Valid {
		return nil
	}
	return &v.Int64
}

func datePtr(d pgtype.Date) *string {
	if !d.Valid {
		return nil
	}
	s := d.Time.Format("2006-01-02")
	return &s
}

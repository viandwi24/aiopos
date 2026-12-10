package reports

// Customer report (PAR-04): what each customer bought in a range, how much they still owe, and when
// they last came. It counts the orders SalesTotals counts, so a customer's figures add up to the
// orders GET /v1/orders?customer_id lists for them.

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/core/reports/api"
	"pos/api/internal/core/reports/store"
	"pos/api/internal/platform/apperr"
)

var _ api.CustomerReports = (*Service)(nil)

func customerSort(s string) (string, error) {
	switch s {
	case "":
		return api.CustomerSortSpent, nil
	case api.CustomerSortSpent, api.CustomerSortOrders, api.CustomerSortLastVisit, api.CustomerSortOutstanding, api.CustomerSortName:
		return s, nil
	}
	return "", apperr.ErrBadRequest.WithDetail("sort %q tidak dikenal; pilih spent, orders, last_visit, outstanding, atau name.", s)
}

func averageOf(total, n int64) int64 {
	if n <= 0 {
		return 0
	}
	return (total + n/2) / n
}

// Customers implements api.CustomerReports.
func (s *Service) Customers(ctx context.Context, businessID uuid.UUID, cq api.CustomerQuery) (api.CustomerReport, error) {
	sortBy, err := customerSort(cq.Sort)
	if err != nil {
		return api.CustomerReport{}, err
	}
	out := api.CustomerReport{Sort: sortBy, Customers: []api.CustomerRow{}}
	h, err := s.inRange(ctx, businessID, cq.From, cq.To, cq.Outlets, func(ctx context.Context, q *store.Queries, w window) error {
		rows, err := q.CustomerReport(ctx, store.CustomerReportParams{
			BusinessID: businessID, FromTs: &w.from, ToTs: &w.to, OutletIds: cq.Outlets,
		})
		if err != nil {
			return fmt.Errorf("customer report: %w", err)
		}
		t := &out.Totals
		t.Name = "Total"
		for _, r := range rows {
			id := r.CustomerID
			c := api.CustomerRow{
				CustomerID: &id, Name: r.Name, Phone: textPtr(r.Phone), OrderCount: r.OrderCount, TotalSpent: r.TotalSpent,
				Refunds: r.Refunds, NetSpent: r.TotalSpent - r.Refunds, AverageOrder: averageOf(r.TotalSpent, r.OrderCount),
				Outstanding: r.Outstanding,
			}
			if r.LastVisitAt != nil {
				v := *r.LastVisitAt
				c.LastVisit = &v
			}
			out.Customers = append(out.Customers, c)
			t.OrderCount += c.OrderCount
			t.TotalSpent += c.TotalSpent
			t.Refunds += c.Refunds
			t.Outstanding += c.Outstanding
			if c.LastVisit != nil && (t.LastVisit == nil || c.LastVisit.After(*t.LastVisit)) {
				v := *c.LastVisit
				t.LastVisit = &v
			}
		}
		t.NetSpent = t.TotalSpent - t.Refunds
		t.AverageOrder = averageOf(t.TotalSpent, t.OrderCount)
		return nil
	})
	out.Header = h
	sortCustomers(out.Customers, sortBy)
	return out, err
}

// sortCustomers orders the rows: the figure of the sort first (largest first; name A to Z), then
// name, then id, so the order never depends on the database.
func sortCustomers(rows []api.CustomerRow, by string) {
	less := func(a, b api.CustomerRow) (decided, lt bool) {
		switch by {
		case api.CustomerSortOrders:
			return a.OrderCount != b.OrderCount, a.OrderCount > b.OrderCount
		case api.CustomerSortOutstanding:
			return a.Outstanding != b.Outstanding, a.Outstanding > b.Outstanding
		case api.CustomerSortLastVisit:
			switch {
			case a.LastVisit == nil && b.LastVisit == nil:
				return false, false
			case a.LastVisit == nil:
				return true, false
			case b.LastVisit == nil:
				return true, true
			}
			return !a.LastVisit.Equal(*b.LastVisit), a.LastVisit.After(*b.LastVisit)
		case api.CustomerSortName:
			return false, false
		}
		return a.NetSpent != b.NetSpent, a.NetSpent > b.NetSpent
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if d, lt := less(rows[i], rows[j]); d {
			return lt
		}
		ni, nj := strings.ToLower(rows[i].Name), strings.ToLower(rows[j].Name)
		if ni != nj {
			return ni < nj
		}
		return rows[i].CustomerID.String() < rows[j].CustomerID.String()
	})
}

// ExportCustomers implements api.CustomerReports. Like every export it ignores the plan's history
// limit.
func (s *Service) ExportCustomers(ctx context.Context, businessID uuid.UUID, format string, cq api.CustomerQuery) (api.ExportFile, error) {
	if format == "" {
		format = "xlsx"
	}
	if format != "xlsx" && format != "csv" {
		return api.ExportFile{}, apperr.ErrBadRequest.WithDetail("Format ekspor %q tidak dikenal; pilih xlsx atau csv.", format)
	}
	ctx = context.WithValue(ctx, historyExempt{}, true)
	r, err := s.Customers(ctx, businessID, cq)
	if err != nil {
		return api.ExportFile{}, err
	}
	tables := customerTables(r)
	name := fmt.Sprintf("laporan-customers-%s-%s.%s", cq.From, cq.To, format)
	if format == "csv" {
		data, err := writeCSV(tables)
		return api.ExportFile{Data: data, ContentType: "text/csv; charset=utf-8", FileName: name}, err
	}
	data, err := writeXLSX(tables)
	return api.ExportFile{Data: data, ContentType: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", FileName: name}, err
}

func customerTables(r api.CustomerReport) []table {
	loc, err := time.LoadLocation(r.Timezone)
	if err != nil {
		loc = time.UTC
	}
	t := table{title: "Pelanggan", headers: []string{"Pelanggan", "Nomor HP", "Jumlah transaksi", "Total belanja", "Refund",
		"Belanja bersih", "Rata-rata per transaksi", "Terakhir datang", "Sisa kasbon"}}
	row := func(x api.CustomerRow) []any {
		return []any{x.Name, optStr(x.Phone), x.OrderCount, x.TotalSpent, x.Refunds, x.NetSpent, x.AverageOrder, optTime(x.LastVisit, loc), x.Outstanding}
	}
	for _, x := range r.Customers {
		t.rows = append(t.rows, row(x))
	}
	t.rows = append(t.rows, row(r.Totals))
	return []table{t}
}

package reports

// The extra reports (PAR-08): sales by category, refunds and voids, visitors. Each runs in one tenant
// read transaction and counts the same orders, refunds and voids as the standard reports, so the
// figures reconcile (see api/extra.go and docs/specs/reports.md).

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/reports/api"
	"pos/api/internal/core/reports/store"
	"pos/api/internal/platform/apperr"
)

var (
	_ api.ExtraReports  = (*Service)(nil)
	_ api.TableRenderer = (*Service)(nil)
)

// SalesByCategory implements api.ExtraReports. It is the per-category part of the per-product report,
// so its total is the per-product total and the summary's.
func (s *Service) SalesByCategory(ctx context.Context, businessID uuid.UUID, sq api.SalesQuery) (api.CategoryReport, error) {
	out := api.CategoryReport{Categories: []api.ProductRow{}}
	h, err := s.inRange(ctx, businessID, sq.From, sq.To, sq.Outlets, func(ctx context.Context, q *store.Queries, w window) error {
		var err error
		_, out.Categories, out.Totals, err = productRows(ctx, q, businessID, w, sq.Outlets, sq.ShowProfit)
		return err
	})
	out.Header = h
	return out, err
}

func memberPtr(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

func nullMemberPtr(id uuid.NullUUID) *uuid.UUID {
	if !id.Valid {
		return nil
	}
	return &id.UUID
}

// VoidsRefunds implements api.ExtraReports.
func (s *Service) VoidsRefunds(ctx context.Context, businessID uuid.UUID, sq api.SalesQuery) (api.VoidRefundReport, error) {
	out := api.VoidRefundReport{Entries: []api.VoidRefundEntry{}, ByReason: []api.ReasonRow{}, ByActor: []api.ActorRow{}}
	h, err := s.inRange(ctx, businessID, sq.From, sq.To, sq.Outlets, func(ctx context.Context, q *store.Queries, w window) error {
		refunds, err := q.RefundEntries(ctx, store.RefundEntriesParams{BusinessID: businessID, FromTs: w.from, ToTs: w.to, OutletIds: sq.Outlets})
		if err != nil {
			return fmt.Errorf("refund entries: %w", err)
		}
		rlines, err := q.RefundEntryLines(ctx, store.RefundEntryLinesParams{BusinessID: businessID, FromTs: w.from, ToTs: w.to, OutletIds: sq.Outlets})
		if err != nil {
			return fmt.Errorf("refund entry lines: %w", err)
		}
		items := map[uuid.UUID][]api.VoidRefundItem{}
		for _, l := range rlines {
			items[l.RefundID] = append(items[l.RefundID], api.VoidRefundItem{
				ProductName: l.ProductName, VariantName: l.VariantName, Qty: trimDecimal(l.Qty), Amount: l.Amount,
			})
		}
		for _, r := range refunds {
			e := api.VoidRefundEntry{
				Kind: api.EntryRefund, ID: r.ID, OrderID: r.OrderID, OrderNumber: r.OrderNumber, OccurredAt: r.CreatedAt,
				OutletID: r.OutletID, OutletName: r.OutletName, Amount: r.Total, ItemsValue: r.ItemsValue,
				ReasonCode: r.ReasonCode, ActorID: memberPtr(r.CreatedBy), ActorName: r.CreatedByName,
				ApproverID: memberPtr(r.ApprovedBy), ApproverName: r.ApprovedByName, Items: items[r.ID],
			}
			if r.ReasonNote.Valid {
				e.ReasonNote = r.ReasonNote.String
			}
			out.Entries = append(out.Entries, e)
		}

		orders, err := q.VoidedOrderEntries(ctx, store.VoidedOrderEntriesParams{BusinessID: businessID, FromTs: &w.from, ToTs: &w.to, OutletIds: sq.Outlets})
		if err != nil {
			return fmt.Errorf("voided orders: %w", err)
		}
		lines, err := q.VoidedLineEntries(ctx, store.VoidedLineEntriesParams{BusinessID: businessID, FromTs: &w.from, ToTs: &w.to, OutletIds: sq.Outlets})
		if err != nil {
			return fmt.Errorf("voided lines: %w", err)
		}
		whole := make(map[uuid.UUID]*api.VoidRefundEntry, len(orders))
		first := len(out.Entries)
		for _, o := range orders {
			e := api.VoidRefundEntry{
				Kind: api.EntryVoidOrder, ID: o.ID, OrderID: o.ID, OrderNumber: o.Number, OutletID: o.OutletID, OutletName: o.OutletName,
				ReasonCode: textValue(o.VoidReason), ReasonNote: textValue(o.VoidReasonNote),
				ActorID: nullMemberPtr(o.VoidedBy), ActorName: o.VoidedByName,
				ApproverID: nullMemberPtr(o.VoidApprovedBy), ApproverName: o.ApprovedByName, Items: []api.VoidRefundItem{},
			}
			if o.VoidedAt != nil {
				e.OccurredAt = *o.VoidedAt
			}
			out.Entries = append(out.Entries, e)
		}
		for i := range out.Entries[first:] {
			e := &out.Entries[first+i]
			whole[e.OrderID] = e
		}
		for _, l := range lines {
			item := api.VoidRefundItem{ProductName: l.ProductName, VariantName: l.VariantName, Qty: trimDecimal(l.Qty), Amount: l.Gross}
			out.Totals.VoidAmount += l.Gross
			if l.OrderStatus == "voided" {
				if e := whole[l.OrderID]; e != nil {
					e.Items = append(e.Items, item)
					e.Amount += l.Gross
				}
				continue
			}
			e := api.VoidRefundEntry{
				Kind: api.EntryVoidLine, ID: l.ID, OrderID: l.OrderID, OrderNumber: l.OrderNumber, OutletID: l.OutletID, OutletName: l.OutletName,
				Amount: l.Gross, ReasonCode: textValue(l.VoidReason), ReasonNote: textValue(l.VoidReasonNote),
				ActorID: nullMemberPtr(l.VoidedBy), ActorName: l.VoidedByName,
				ApproverID: nullMemberPtr(l.VoidApprovedBy), ApproverName: l.ApprovedByName, Items: []api.VoidRefundItem{item},
			}
			if l.VoidedAt != nil {
				e.OccurredAt = *l.VoidedAt
			}
			out.Entries = append(out.Entries, e)
		}
		return nil
	})
	out.Header = h
	if err != nil {
		return out, err
	}
	sort.SliceStable(out.Entries, func(i, j int) bool {
		a, b := out.Entries[i], out.Entries[j]
		if !a.OccurredAt.Equal(b.OccurredAt) {
			return a.OccurredAt.After(b.OccurredAt)
		}
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		return a.ID.String() < b.ID.String()
	})
	summariseEntries(&out)
	return out, nil
}

func textValue(t pgtype.Text) string {
	if !t.Valid {
		return ""
	}
	return t.String
}

// summariseEntries fills the totals and the per-reason and per-member rows from the entries.
func summariseEntries(out *api.VoidRefundReport) {
	type reasonKey struct{ kind, code string }
	reasons := map[reasonKey]*api.ReasonRow{}
	actors := map[uuid.UUID]*api.ActorRow{}
	actor := func(e api.VoidRefundEntry) *api.ActorRow {
		id := uuid.Nil
		if e.ActorID != nil {
			id = *e.ActorID
		}
		a, ok := actors[id]
		if !ok {
			a = &api.ActorRow{MemberID: id, Name: e.ActorName}
			actors[id] = a
		}
		return a
	}
	t := &out.Totals
	for _, e := range out.Entries {
		k := reasonKey{e.Kind, e.ReasonCode}
		r, ok := reasons[k]
		if !ok {
			r = &api.ReasonRow{Kind: e.Kind, ReasonCode: e.ReasonCode}
			reasons[k] = r
		}
		r.Count++
		r.Amount += e.Amount
		a := actor(e)
		switch e.Kind {
		case api.EntryRefund:
			t.RefundCount++
			t.RefundAmount += e.Amount
			t.RefundItemsValue += e.ItemsValue
			a.RefundCount++
			a.RefundAmount += e.Amount
		case api.EntryVoidOrder:
			t.VoidOrderCount++
			a.VoidOrderCount++
			a.VoidAmount += e.Amount
		case api.EntryVoidLine:
			t.VoidLineCount++
			a.VoidLineCount++
			a.VoidAmount += e.Amount
		}
	}
	for _, r := range reasons {
		out.ByReason = append(out.ByReason, *r)
	}
	sort.Slice(out.ByReason, func(i, j int) bool {
		a, b := out.ByReason[i], out.ByReason[j]
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		return a.ReasonCode < b.ReasonCode
	})
	for _, a := range actors {
		out.ByActor = append(out.ByActor, *a)
	}
	sort.Slice(out.ByActor, func(i, j int) bool {
		a, b := out.ByActor[i], out.ByActor[j]
		if a.RefundAmount+a.VoidAmount != b.RefundAmount+b.VoidAmount {
			return a.RefundAmount+a.VoidAmount > b.RefundAmount+b.VoidAmount
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.MemberID.String() < b.MemberID.String()
	})
}

func visitorGroup(g string) (string, error) {
	switch g {
	case "":
		return api.VisitorByHour, nil
	case api.VisitorByHour, api.VisitorByWeekday, api.VisitorByDay, api.VisitorByMonth:
		return g, nil
	}
	return "", apperr.ErrBadRequest.WithDetail("group %q tidak dikenal; pilih hour, weekday, day, atau month.", g)
}

// visitorKeys are the buckets of the grouping that lie in the window, in order.
func visitorKeys(group string, w window) []string {
	switch group {
	case api.VisitorByHour:
		keys := make([]string, 24)
		for i := range keys {
			keys[i] = fmt.Sprintf("%02d", i)
		}
		return keys
	case api.VisitorByWeekday:
		return []string{"1", "2", "3", "4", "5", "6", "7"}
	}
	first := w.from.In(w.loc)
	first = time.Date(first.Year(), first.Month(), first.Day(), 0, 0, 0, 0, time.UTC)
	last := w.to.In(w.loc).Add(-time.Nanosecond)
	last = time.Date(last.Year(), last.Month(), last.Day(), 0, 0, 0, 0, time.UTC)
	var keys []string
	if group == api.VisitorByDay {
		for d := first; !d.After(last); d = d.AddDate(0, 0, 1) {
			keys = append(keys, d.Format("2006-01-02"))
		}
		return keys
	}
	for d := time.Date(first.Year(), first.Month(), 1, 0, 0, 0, 0, time.UTC); !d.After(last); d = d.AddDate(0, 1, 0) {
		keys = append(keys, d.Format("2006-01"))
	}
	return keys
}

// Visitors implements api.ExtraReports.
func (s *Service) Visitors(ctx context.Context, businessID uuid.UUID, vq api.VisitorQuery) (api.VisitorReport, error) {
	group, err := visitorGroup(vq.Group)
	if err != nil {
		return api.VisitorReport{}, err
	}
	out := api.VisitorReport{Group: group, Rows: []api.VisitorRow{}}
	h, err := s.inRange(ctx, businessID, vq.From, vq.To, vq.Outlets, func(ctx context.Context, q *store.Queries, w window) error {
		rows, err := q.VisitorBuckets(ctx, store.VisitorBucketsParams{
			Grp: group, Tz: w.tz, BusinessID: businessID, FromTs: &w.from, ToTs: &w.to, OutletIds: vq.Outlets,
		})
		if err != nil {
			return fmt.Errorf("visitor buckets: %w", err)
		}
		got := make(map[string]store.VisitorBucketsRow, len(rows))
		for _, r := range rows {
			got[r.Bucket] = r
		}
		var peak int64
		for _, key := range visitorKeys(group, w) {
			r := got[key]
			row := api.VisitorRow{Key: key, OrderCount: r.OrderCount, TotalSales: r.TotalSales, AverageOrder: averageOf(r.TotalSales, r.OrderCount)}
			out.Rows = append(out.Rows, row)
			out.Totals.OrderCount += row.OrderCount
			out.Totals.TotalSales += row.TotalSales
			if row.OrderCount > peak {
				peak, out.Peak = row.OrderCount, key
			}
		}
		out.Totals.AverageOrder = averageOf(out.Totals.TotalSales, out.Totals.OrderCount)
		return nil
	})
	out.Header = h
	return out, err
}

// weekdayName is the Indonesian name of an ISO weekday key.
var weekdayName = map[string]string{"1": "Senin", "2": "Selasa", "3": "Rabu", "4": "Kamis", "5": "Jumat", "6": "Sabtu", "7": "Minggu"}

func visitorLabel(group, key string) string {
	switch group {
	case api.VisitorByHour:
		n, _ := strconv.Atoi(key)
		return fmt.Sprintf("%02d.00-%02d.59", n, n)
	case api.VisitorByWeekday:
		return weekdayName[key]
	}
	return key
}

func categoryTables(r api.CategoryReport) []table {
	row := func(p api.ProductRow, name string) []any {
		return []any{name, p.Qty, p.RefundedQty, p.GrossSales, p.Discounts, p.Refunds, p.TaxInsidePrice, p.NetSales, optInt(p.GrossProfit)}
	}
	t := table{title: "Per kategori", headers: []string{"Kategori", "Terjual", "Direfund", "Penjualan kotor", "Diskon", "Refund",
		"Pajak dalam harga", "Penjualan bersih", "Laba kotor"}}
	for _, p := range r.Categories {
		name := p.CategoryName
		if name == "" {
			name = "Tanpa kategori"
		}
		t.rows = append(t.rows, row(p, name))
	}
	t.rows = append(t.rows, row(r.Totals, "Total"))
	return []table{t}
}

var reasonText = map[string]string{
	"returned": "Barang dikembalikan", "wrong_order": "Salah pesanan", "overpaid": "Kelebihan bayar", "other": "Lainnya",
	"customer_cancelled": "Pelanggan batal", "wrong_input": "Salah input", "out_of_stock": "Barang habis",
}

var kindText = map[string]string{api.EntryRefund: "Refund", api.EntryVoidOrder: "Batal pesanan", api.EntryVoidLine: "Batal baris"}

func reasonLabel(code string) string {
	if t, ok := reasonText[code]; ok {
		return t
	}
	return code
}

func joinItems(items []api.VoidRefundItem) string {
	s := ""
	for i, it := range items {
		if i > 0 {
			s += "; "
		}
		name := it.ProductName
		if it.VariantName != "" {
			name += " " + it.VariantName
		}
		s += it.Qty + " x " + name
	}
	return s
}

func voidRefundTables(r api.VoidRefundReport) []table {
	loc, err := time.LoadLocation(r.Timezone)
	if err != nil {
		loc = time.UTC
	}
	e := table{title: "Daftar", headers: []string{"Waktu", "Jenis", "Nomor pesanan", "Outlet", "Barang", "Nilai", "Alasan", "Keterangan", "Pelaku", "Penyetuju"}}
	for _, x := range r.Entries {
		e.rows = append(e.rows, []any{optTime(&x.OccurredAt, loc), kindText[x.Kind], x.OrderNumber, x.OutletName, joinItems(x.Items), x.Amount,
			reasonLabel(x.ReasonCode), x.ReasonNote, x.ActorName, x.ApproverName})
	}
	re := table{title: "Per alasan", headers: []string{"Jenis", "Alasan", "Jumlah", "Nilai"}}
	for _, x := range r.ByReason {
		re.rows = append(re.rows, []any{kindText[x.Kind], reasonLabel(x.ReasonCode), x.Count, x.Amount})
	}
	ac := table{title: "Per pelaku", headers: []string{"Pelaku", "Refund (jumlah)", "Refund (nilai)", "Pesanan batal", "Baris batal", "Nilai batal"}}
	for _, x := range r.ByActor {
		ac.rows = append(ac.rows, []any{x.Name, x.RefundCount, x.RefundAmount, x.VoidOrderCount, x.VoidLineCount, x.VoidAmount})
	}
	t := r.Totals
	ac.rows = append(ac.rows, []any{"Total", t.RefundCount, t.RefundAmount, t.VoidOrderCount, t.VoidLineCount, t.VoidAmount})
	return []table{e, re, ac}
}

func visitorTables(r api.VisitorReport) []table {
	t := table{title: "Pengunjung", headers: []string{"Waktu", "Jumlah transaksi", "Total penjualan", "Rata-rata per transaksi"}}
	for _, x := range r.Rows {
		t.rows = append(t.rows, []any{visitorLabel(r.Group, x.Key), x.OrderCount, x.TotalSales, x.AverageOrder})
	}
	t.rows = append(t.rows, []any{"Total", r.Totals.OrderCount, r.Totals.TotalSales, r.Totals.AverageOrder})
	if r.Peak != "" {
		t.rows = append(t.rows, []any{"Tersibuk: " + visitorLabel(r.Group, r.Peak), nil, nil, nil})
	}
	return []table{t}
}

func exportFormat(format string) (string, error) {
	if format == "" {
		return "xlsx", nil
	}
	if format != "xlsx" && format != "csv" {
		return "", apperr.ErrBadRequest.WithDetail("Format ekspor %q tidak dikenal; pilih xlsx atau csv.", format)
	}
	return format, nil
}

func renderTables(format, name string, tables []table) (api.ExportFile, error) {
	if format == "csv" {
		data, err := writeCSV(tables)
		return api.ExportFile{Data: data, ContentType: "text/csv; charset=utf-8", FileName: name + ".csv"}, err
	}
	data, err := writeXLSX(tables)
	return api.ExportFile{Data: data, ContentType: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", FileName: name + ".xlsx"}, err
}

// Render implements api.TableRenderer.
func (s *Service) Render(format, name string, tables []api.Table) (api.ExportFile, error) {
	format, err := exportFormat(format)
	if err != nil {
		return api.ExportFile{}, err
	}
	in := make([]table, 0, len(tables))
	for _, t := range tables {
		in = append(in, table{title: t.Title, headers: t.Headers, rows: t.Rows})
	}
	return renderTables(format, name, in)
}

// ExportSalesByCategory implements api.ExtraReports. Like every export it ignores the plan's history limit.
func (s *Service) ExportSalesByCategory(ctx context.Context, businessID uuid.UUID, format string, sq api.SalesQuery) (api.ExportFile, error) {
	format, err := exportFormat(format)
	if err != nil {
		return api.ExportFile{}, err
	}
	r, err := s.SalesByCategory(context.WithValue(ctx, historyExempt{}, true), businessID, sq)
	if err != nil {
		return api.ExportFile{}, err
	}
	return renderTables(format, fmt.Sprintf("laporan-sales-by-category-%s-%s", sq.From, sq.To), categoryTables(r))
}

// ExportVoidsRefunds implements api.ExtraReports.
func (s *Service) ExportVoidsRefunds(ctx context.Context, businessID uuid.UUID, format string, sq api.SalesQuery) (api.ExportFile, error) {
	format, err := exportFormat(format)
	if err != nil {
		return api.ExportFile{}, err
	}
	r, err := s.VoidsRefunds(context.WithValue(ctx, historyExempt{}, true), businessID, sq)
	if err != nil {
		return api.ExportFile{}, err
	}
	return renderTables(format, fmt.Sprintf("laporan-refunds-voids-%s-%s", sq.From, sq.To), voidRefundTables(r))
}

// ExportVisitors implements api.ExtraReports.
func (s *Service) ExportVisitors(ctx context.Context, businessID uuid.UUID, format string, vq api.VisitorQuery) (api.ExportFile, error) {
	format, err := exportFormat(format)
	if err != nil {
		return api.ExportFile{}, err
	}
	r, err := s.Visitors(context.WithValue(ctx, historyExempt{}, true), businessID, vq)
	if err != nil {
		return api.ExportFile{}, err
	}
	return renderTables(format, fmt.Sprintf("laporan-visitors-%s-%s-%s", r.Group, vq.From, vq.To), visitorTables(r))
}

package reports

// Export of the standard reports to .xlsx and .csv (US-132, CORE-31 rule 3). The file holds exactly
// what the JSON report holds for the same caller: figures the caller may not see stay empty.

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"

	"pos/api/internal/core/reports/api"
	"pos/api/internal/platform/apperr"
)

// table is one sheet of an export. A cell is a string, an int64 (rupiah or a count), or nil (empty).
type table struct {
	title   string
	headers []string
	rows    [][]any
}

// Export implements api.Standard.
func (s *Service) Export(ctx context.Context, businessID uuid.UUID, report, format string, q api.SalesQuery) (api.ExportFile, error) {
	if format == "" {
		format = "xlsx"
	}
	if format != "xlsx" && format != "csv" {
		return api.ExportFile{}, apperr.ErrBadRequest.WithDetail("Format ekspor %q tidak dikenal; pilih xlsx atau csv.", format)
	}
	ctx = context.WithValue(ctx, historyExempt{}, true) // an export is never limited by the plan
	var tables []table
	switch report {
	case api.ReportSalesSummary:
		r, err := s.SalesSummary(ctx, businessID, q)
		if err != nil {
			return api.ExportFile{}, err
		}
		tables = summaryTables(r)
	case api.ReportSalesByProduct:
		r, err := s.SalesByProduct(ctx, businessID, q)
		if err != nil {
			return api.ExportFile{}, err
		}
		tables = productTables(r)
	case api.ReportPaymentMethods:
		r, err := s.PaymentMethods(ctx, businessID, q)
		if err != nil {
			return api.ExportFile{}, err
		}
		tables = paymentTables(r)
	case api.ReportShiftsCashiers:
		r, err := s.ShiftsCashiers(ctx, businessID, q)
		if err != nil {
			return api.ExportFile{}, err
		}
		tables = shiftTables(r)
	case api.ReportReceivables:
		r, err := s.Receivables(ctx, businessID, q)
		if err != nil {
			return api.ExportFile{}, err
		}
		tables = receivableTables(r)
	case api.ReportProfitLoss:
		r, err := s.ProfitLoss(ctx, businessID, q)
		if err != nil {
			return api.ExportFile{}, err
		}
		tables = profitLossTables(r)
	case api.ReportStockValue:
		r, err := s.StockValue(ctx, businessID, q)
		if err != nil {
			return api.ExportFile{}, err
		}
		tables = stockValueTables(r)
	default:
		return api.ExportFile{}, apperr.ErrBadRequest.WithDetail("Laporan %q tidak dikenal.", report)
	}
	name := fmt.Sprintf("laporan-%s-%s-%s.%s", report, q.From, q.To, format)
	if format == "csv" {
		data, err := writeCSV(tables)
		return api.ExportFile{Data: data, ContentType: "text/csv; charset=utf-8", FileName: name}, err
	}
	data, err := writeXLSX(tables)
	return api.ExportFile{Data: data, ContentType: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", FileName: name}, err
}

func optInt(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}

func optStr(p *string) any {
	if p == nil {
		return nil
	}
	return *p
}

func optTime(t *time.Time, loc *time.Location) any {
	if t == nil {
		return nil
	}
	return t.In(loc).Format("2006-01-02 15:04")
}

func summaryTables(r api.SalesSummary) []table {
	rows := [][]any{
		{"Dari", r.From}, {"Sampai", r.To}, {"Zona waktu", r.Timezone},
		{"Penjualan kotor", r.GrossSales}, {"Diskon", r.Discounts}, {"Refund", r.Refunds},
		{"Penjualan bersih", r.NetSales}, {"Pajak", r.Tax}, {"Biaya layanan", r.ServiceCharge},
		{"Total tagihan", r.TotalSales}, {"Jumlah transaksi", r.OrderCount}, {"Jumlah pembayaran", r.PaymentCount},
		{"Rata-rata per transaksi", r.AverageOrder}, {"Laba kotor", optInt(r.GrossProfit)},
		{"Baris tanpa harga modal", r.LinesWithoutCost},
		{"Perangkat belum sinkron", strings.Join(r.DevicesNotSynced, ", ")},
	}
	return []table{{title: "Ringkasan", headers: []string{"Keterangan", "Nilai"}, rows: rows}}
}

func productTables(r api.ProductReport) []table {
	row := func(p api.ProductRow, first ...any) []any {
		return append(first, p.Qty, p.RefundedQty, p.GrossSales, p.Discounts, p.Refunds, p.TaxInsidePrice, p.NetSales,
			optInt(p.GrossProfit), p.LinesWithoutCost)
	}
	figures := []string{"Terjual", "Direfund", "Penjualan kotor", "Diskon", "Refund", "Pajak dalam harga", "Penjualan bersih", "Laba kotor", "Baris tanpa harga modal"}
	v := table{title: "Per varian", headers: append([]string{"Produk", "Varian", "SKU", "Kategori"}, figures...)}
	for _, p := range r.Variants {
		v.rows = append(v.rows, row(p, p.ProductName, p.VariantName, p.SKU, p.CategoryName))
	}
	v.rows = append(v.rows, row(r.Totals, "Total", "", "", ""))
	c := table{title: "Per kategori", headers: append([]string{"Kategori"}, figures...)}
	for _, p := range r.Categories {
		name := p.CategoryName
		if name == "" {
			name = "Tanpa kategori"
		}
		c.rows = append(c.rows, row(p, name))
	}
	c.rows = append(c.rows, row(r.Totals, "Total"))
	return []table{v, c}
}

func paymentTables(r api.PaymentReport) []table {
	t := table{title: "Per metode bayar", headers: []string{"Metode", "Kode", "Jumlah pembayaran", "Nilai", "Jumlah refund",
		"Dikembalikan", "Bersih", "Pelunasan kasbon (jumlah)", "Pelunasan kasbon (nilai)"}}
	row := func(m api.MethodRow, name, code string) []any {
		return []any{name, code, m.PaymentCount, m.Amount, m.RefundCount, m.Refunded, m.Net, m.CollectedCount, m.Collected}
	}
	for _, m := range r.Methods {
		t.rows = append(t.rows, row(m, m.Name, m.MethodCode))
	}
	t.rows = append(t.rows, row(r.Totals, "Total", ""))
	return []table{t}
}

func shiftTables(r api.ShiftCashierReport) []table {
	loc, err := time.LoadLocation(r.Timezone)
	if err != nil {
		loc = time.UTC
	}
	s := table{title: "Shift", headers: []string{"Outlet", "Perangkat", "Status", "Dibuka oleh", "Dibuka", "Ditutup oleh", "Ditutup",
		"Kas awal", "Kas seharusnya", "Kas dihitung", "Selisih", "Transaksi", "Nilai penjualan"}}
	for _, x := range r.Shifts {
		s.rows = append(s.rows, []any{x.OutletName, x.DeviceCode, x.Status, x.OpenedByName, optTime(&x.OpenedAt, loc),
			optStr(x.ClosedByName), optTime(x.ClosedAt, loc), x.OpeningCash, optInt(x.ExpectedCash), optInt(x.CountedCash),
			optInt(x.Variance), x.OrderCount, x.SalesTotal})
	}
	c := table{title: "Kasir", headers: []string{"Kasir", "Transaksi", "Nilai penjualan", "Pesanan batal", "Baris batal",
		"Nilai batal", "Refund", "Nilai refund"}}
	row := func(x api.CashierRow, name string) []any {
		return []any{name, x.OrderCount, x.TotalSales, x.VoidCount, x.VoidedLines, x.VoidAmount, x.RefundCount, x.RefundAmount}
	}
	for _, x := range r.Cashiers {
		c.rows = append(c.rows, row(x, x.Name))
	}
	c.rows = append(c.rows, row(r.Totals, "Total"))
	return []table{s, c}
}

func receivableTables(r api.ReceivableReport) []table {
	t := table{title: "Kasbon", headers: []string{"Pelanggan", "Jumlah kasbon", "Total", "Terbayar", "Dihapusbukukan", "Sisa",
		"Jatuh tempo terdekat", "Terlambat (nilai)", "Terlambat (hari)"}}
	row := func(x api.ReceivableRow, name string) []any {
		return []any{name, x.ReceivableCount, x.Total, x.Paid, x.WrittenOff, x.Outstanding, optStr(x.NextDueDate), x.Overdue, x.DaysOverdue}
	}
	for _, x := range r.Customers {
		t.rows = append(t.rows, row(x, x.Name))
	}
	t.rows = append(t.rows, row(r.Totals, "Total"))
	return []table{t}
}

// csvSafe keeps a spreadsheet from reading text as a formula (CSV injection).
func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func cellText(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case int64:
		return strconv.FormatInt(x, 10)
	case string:
		return csvSafe(x)
	default:
		return csvSafe(fmt.Sprint(x))
	}
}

func writeCSV(tables []table) ([]byte, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	for i, t := range tables {
		if len(tables) > 1 {
			if i > 0 {
				_ = w.Write([]string{})
			}
			_ = w.Write([]string{t.title})
		}
		_ = w.Write(t.headers)
		for _, r := range t.rows {
			rec := make([]string, len(r))
			for j, c := range r {
				rec[j] = cellText(c)
			}
			_ = w.Write(rec)
		}
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}

func writeXLSX(tables []table) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close() //nolint:errcheck
	bold, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	if err != nil {
		return nil, err
	}
	numFmt := "#,##0"
	money, err := f.NewStyle(&excelize.Style{CustomNumFmt: &numFmt})
	if err != nil {
		return nil, err
	}
	for i, t := range tables {
		sheet := t.title
		if i == 0 {
			if err := f.SetSheetName(f.GetSheetName(0), sheet); err != nil {
				return nil, err
			}
		} else if _, err := f.NewSheet(sheet); err != nil {
			return nil, err
		}
		for j, h := range t.headers {
			cell, _ := excelize.CoordinatesToCellName(j+1, 1)
			if err := f.SetCellStr(sheet, cell, h); err != nil {
				return nil, err
			}
		}
		last, _ := excelize.CoordinatesToCellName(len(t.headers), 1)
		_ = f.SetCellStyle(sheet, "A1", last, bold)
		for r, row := range t.rows {
			for j, v := range row {
				cell, _ := excelize.CoordinatesToCellName(j+1, r+2)
				switch x := v.(type) {
				case nil:
				case int64:
					if err := f.SetCellInt(sheet, cell, x); err != nil {
						return nil, err
					}
					_ = f.SetCellStyle(sheet, cell, cell, money)
				case string:
					if err := f.SetCellStr(sheet, cell, x); err != nil {
						return nil, err
					}
				default:
					if err := f.SetCellStr(sheet, cell, fmt.Sprint(x)); err != nil {
						return nil, err
					}
				}
			}
		}
		lastCol, _ := excelize.ColumnNumberToName(len(t.headers))
		_ = f.SetColWidth(sheet, "A", lastCol, 16)
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

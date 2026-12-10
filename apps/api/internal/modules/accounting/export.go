package accounting

// Export of the accounting reports to .xlsx and .csv, the same shape as the core report export
// (docs/specs/reports.md): one sheet per table, money as numbers, formulas neutralised in csv.
// The module may not import the core report package, so the small writer is here.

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

	"pos/api/internal/modules/accounting/api"
	"pos/api/internal/platform/apperr"
)

// table is one sheet. A cell is a string, an int64 (rupiah or a count) or nil.
type table struct {
	title   string
	headers []string
	rows    [][]any
}

func day(t time.Time) string { return t.Format(time.DateOnly) }

// Export implements api.Service.
func (s *Service) Export(ctx context.Context, businessID uuid.UUID, q api.ExportQuery) (api.ExportFile, error) {
	format := q.Format
	if format == "" {
		format = "xlsx"
	}
	if format != "xlsx" && format != "csv" {
		return api.ExportFile{}, apperr.ErrBadRequest.WithDetail("Format ekspor %q tidak dikenal; pilih xlsx atau csv.", format)
	}
	var tables []table
	name := ""
	switch q.Report {
	case api.ReportAccounts:
		accs, err := s.Accounts(ctx, businessID, true)
		if err != nil {
			return api.ExportFile{}, err
		}
		tables = accountTables(accs)
		name = "daftar-akun"
	case api.ReportJournal:
		// Every entry of the range, in pages of the maximum size.
		var items []api.Entry
		for off := 0; ; off += api.MaxJournalPage {
			p, err := s.Journal(ctx, businessID, api.JournalFilter{From: q.From, To: q.To, OutletID: q.OutletID, AccountID: q.AccountID, Limit: api.MaxJournalPage, Offset: off})
			if err != nil {
				return api.ExportFile{}, err
			}
			items = append(items, p.Items...)
			if int64(off+api.MaxJournalPage) >= p.Total || len(p.Items) == 0 {
				break
			}
		}
		tables = journalTables(items)
		name = fmt.Sprintf("jurnal-%s-%s", day(q.From), day(q.To))
	case api.ReportLedger:
		if q.AccountID == nil {
			return api.ExportFile{}, apperr.ErrBadRequest.WithDetail("Buku besar butuh account_id.")
		}
		var l api.Ledger
		for off := 0; ; off += api.MaxLedgerPage {
			p, err := s.Ledger(ctx, businessID, *q.AccountID, q.From, q.To, q.OutletID, api.MaxLedgerPage, off)
			if err != nil {
				return api.ExportFile{}, err
			}
			if off == 0 {
				l = p
				l.Lines = nil
			}
			l.Lines = append(l.Lines, p.Lines...)
			if int64(off+api.MaxLedgerPage) >= p.Total || len(p.Lines) == 0 {
				break
			}
		}
		tables = ledgerTables(l)
		name = fmt.Sprintf("buku-besar-%s-%s", day(q.From), day(q.To))
	case api.ReportProfitLoss:
		r, err := s.ProfitLoss(ctx, businessID, q.From, q.To, q.OutletID)
		if err != nil {
			return api.ExportFile{}, err
		}
		tables = profitLossTables(r)
		name = fmt.Sprintf("laba-rugi-%s-%s", day(q.From), day(q.To))
	case api.ReportBalance:
		r, err := s.BalanceSheet(ctx, businessID, q.AsOf, q.OutletID)
		if err != nil {
			return api.ExportFile{}, err
		}
		tables = balanceTables(r)
		name = "neraca-" + day(q.AsOf)
	default:
		return api.ExportFile{}, apperr.ErrBadRequest.WithDetail("Laporan %q tidak dikenal.", q.Report)
	}
	name = "akuntansi-" + name + "." + format
	if format == "csv" {
		data, err := writeCSV(tables)
		return api.ExportFile{Data: data, ContentType: "text/csv; charset=utf-8", FileName: name}, err
	}
	data, err := writeXLSX(tables)
	return api.ExportFile{Data: data, ContentType: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", FileName: name}, err
}

var typeLabel = map[string]string{
	api.TypeAsset: "Aset", api.TypeLiability: "Kewajiban", api.TypeEquity: "Modal", api.TypeRevenue: "Pendapatan",
	api.TypeCOGS: "Harga pokok", api.TypeExpense: "Beban",
}

var sourceLabel = map[string]string{
	api.SourceOrder: "Penjualan", api.SourceRefund: "Refund", api.SourcePayment: "Pembayaran susulan", api.SourceCashMovement: "Kas masuk/keluar",
	api.SourceShiftClose: "Selisih kas", api.SourceReceivablePayment: "Pelunasan kasbon", api.SourceReceivableWriteOf: "Hapus buku kasbon",
	api.SourcePurchaseReceipt: "Barang masuk", api.SourceSupplierPayment: "Bayar hutang", api.SourcePurchaseReturn: "Retur ke supplier", api.SourceEntry: "Pembalik", api.SourceManual: "Manual",
}

func accountTables(accs []api.Account) []table {
	rows := make([][]any, 0, len(accs))
	for _, a := range accs {
		status := "Aktif"
		if a.Archived {
			status = "Diarsipkan"
		}
		rows = append(rows, []any{a.Code, a.Name, typeLabel[a.Type], status})
	}
	return []table{{title: "Daftar akun", headers: []string{"Kode", "Nama akun", "Jenis", "Status"}, rows: rows}}
}

func journalTables(items []api.Entry) []table {
	var rows [][]any
	for _, e := range items {
		for _, l := range e.Lines {
			kind := sourceLabel[e.SourceType]
			if e.Kind == api.KindReversal {
				kind += " (pembalik)"
			}
			rows = append(rows, []any{day(e.Date), e.ID.String(), kind, e.Memo, l.AccountCode, l.AccountName, l.Debit, l.Credit})
		}
	}
	return []table{{title: "Jurnal", headers: []string{"Tanggal", "ID jurnal", "Sumber", "Keterangan", "Kode akun", "Nama akun", "Debit", "Kredit"}, rows: rows}}
}

func ledgerTables(l api.Ledger) []table {
	rows := [][]any{{day(l.From), "Saldo awal", nil, nil, l.Opening}}
	for _, x := range l.Lines {
		rows = append(rows, []any{day(x.Date), x.Memo, x.Debit, x.Credit, x.Balance})
	}
	rows = append(rows, []any{day(l.To), "Total dan saldo akhir", l.Debit, l.Credit, l.Closing})
	return []table{{title: "Buku besar " + l.Account.Code, headers: []string{"Tanggal", "Keterangan", "Debit", "Kredit", "Saldo"}, rows: rows}}
}

func profitLossTables(r api.ProfitLoss) []table {
	rows := [][]any{{"Dari", day(r.From)}, {"Sampai", day(r.To)}, {"PENDAPATAN", nil}}
	for _, x := range r.Revenue {
		rows = append(rows, []any{x.Code + " " + x.Name, x.Amount})
	}
	rows = append(rows, []any{"Penjualan bersih", r.NetSales}, []any{"Total pendapatan", r.TotalRevenue}, []any{"HARGA POKOK", nil})
	for _, x := range r.COGS {
		rows = append(rows, []any{x.Code + " " + x.Name, x.Amount})
	}
	rows = append(rows, []any{"Total harga pokok", r.TotalCOGS}, []any{"LABA KOTOR", r.GrossProfit}, []any{"BEBAN", nil})
	for _, x := range r.Expenses {
		rows = append(rows, []any{x.Code + " " + x.Name, x.Amount})
	}
	rows = append(rows, []any{"Total beban", r.TotalExpenses}, []any{"LABA BERSIH", r.NetProfit})
	return []table{{title: "Laba rugi", headers: []string{"Keterangan", "Jumlah"}, rows: rows}}
}

func balanceTables(r api.BalanceSheet) []table {
	rows := [][]any{{"Per tanggal", day(r.AsOf)}, {"ASET", nil}}
	for _, x := range r.Assets {
		rows = append(rows, []any{x.Code + " " + x.Name, x.Amount})
	}
	rows = append(rows, []any{"Total aset", r.TotalAssets}, []any{"KEWAJIBAN", nil})
	for _, x := range r.Liabilities {
		rows = append(rows, []any{x.Code + " " + x.Name, x.Amount})
	}
	rows = append(rows, []any{"Total kewajiban", r.TotalLiabilities}, []any{"MODAL", nil})
	for _, x := range r.Equity {
		rows = append(rows, []any{x.Code + " " + x.Name, x.Amount})
	}
	rows = append(rows, []any{"Laba berjalan", r.CurrentEarnings}, []any{"Total modal dan laba", r.TotalEquity + r.CurrentEarnings},
		[]any{"Total kewajiban dan modal", r.TotalLiabEquity})
	return []table{{title: "Neraca", headers: []string{"Keterangan", "Jumlah"}, rows: rows}}
}

// cellText is a cell as csv text. Text that a spreadsheet would read as a formula gets a leading quote.
func cellText(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case int64:
		return strconv.FormatInt(x, 10)
	case string:
		if x != "" && strings.ContainsRune("=+-@\t\r", rune(x[0])) {
			return "'" + x
		}
		return x
	}
	return fmt.Sprint(v)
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
				default:
					if err := f.SetCellStr(sheet, cell, fmt.Sprint(x)); err != nil {
						return nil, err
					}
				}
			}
		}
		lastCol, _ := excelize.ColumnNumberToName(len(t.headers))
		_ = f.SetColWidth(sheet, "A", lastCol, 18)
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

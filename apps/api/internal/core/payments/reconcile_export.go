// Excel and CSV of the reconciliation and the settlement report (PKG-03). Same shape as the other exports
// (docs/specs/reports.md): one sheet per table, money as numbers, formulas neutralised in csv.

package payments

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

	"pos/api/internal/core/payments/api"
	"pos/api/internal/platform/apperr"
)

type table struct {
	title   string
	headers []string
	rows    [][]any
}

const (
	xlsxType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	csvType  = "text/csv; charset=utf-8"
	// maxExportRows bounds one export; a longer list asks for a narrower range.
	maxExportRows = 20000
)

var statusLabel = map[string]string{
	api.ReconMatched: "Cocok", api.ReconAmountMismatch: "Nominal beda", api.ReconMissingInPOS: "Tidak ada di POS",
	api.ReconMissingInProvider: "Tidak ada di penyedia", api.ReconUnsettled: "Belum cair",
}

func optI(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}

func dayText(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.Format(time.DateOnly)
}

// Export implements api.Reconciliation.
func (s *IntentService) Export(ctx context.Context, businessID uuid.UUID, report, format string, q api.ReconQuery) (api.File, error) {
	if format == "" {
		format = "xlsx"
	}
	if format != "xlsx" && format != "csv" {
		return api.File{}, apperr.ErrBadRequest.WithDetail("Format ekspor %q tidak dikenal; pilih xlsx atau csv.", format)
	}
	var tables []table
	name := ""
	switch report {
	case "reconciliation":
		q.Limit = api.MaxReconPage
		var rows []api.ReconRow
		for q.Offset = 0; ; q.Offset += api.MaxReconPage {
			page, err := s.Reconcile(ctx, businessID, q)
			if err != nil {
				return api.File{}, err
			}
			rows = append(rows, page.Items...)
			if int64(q.Offset+api.MaxReconPage) >= page.Total || len(page.Items) == 0 {
				break
			}
			if len(rows) >= maxExportRows {
				return api.File{}, apperr.ErrBadRequest.WithDetail("Terlalu banyak baris (lebih dari %d). Persempit rentang tanggal.", maxExportRows)
			}
		}
		tables = []table{reconTable(rows)}
		name = "rekonsiliasi"
	case "settlement":
		rep, err := s.Report(ctx, businessID, q.ProviderCode, q.From, q.To)
		if err != nil {
			return api.File{}, err
		}
		tables = settlementTables(rep)
		name = "pencairan"
	default:
		return api.File{}, apperr.ErrBadRequest.WithDetail("Laporan %q tidak dikenal; pilih reconciliation atau settlement.", report)
	}
	if q.From != nil && q.To != nil {
		name += fmt.Sprintf("-%s-%s", q.From.Format(time.DateOnly), q.To.Format(time.DateOnly))
	}
	name += "." + format
	if format == "csv" {
		data, err := writeCSV(tables)
		return api.File{Data: data, ContentType: csvType, FileName: name}, err
	}
	data, err := writeXLSX(tables)
	return api.File{Data: data, ContentType: xlsxType, FileName: name}, err
}

func reconTable(rows []api.ReconRow) table {
	t := table{title: "Rekonsiliasi", headers: []string{"Penyedia", "Rujukan", "Status", "Waktu bayar", "Tanggal cair",
		"Nominal POS", "Kotor penyedia", "Biaya penyedia", "Bersih penyedia", "Selisih (penyedia - POS)", "ID tagihan", "Catatan terakhir"}}
	for _, r := range rows {
		var diff any
		if r.ProviderGross != nil && r.POSAmount != nil {
			diff = *r.ProviderGross - *r.POSAmount
		}
		var intent any
		if r.IntentID != nil {
			intent = r.IntentID.String()
		}
		t.rows = append(t.rows, []any{r.ProviderCode, r.ProviderRef, statusLabel[r.Status], r.EventAt.UTC().Format(time.RFC3339),
			dayText(r.SettlementDate), optI(r.POSAmount), optI(r.ProviderGross), optI(r.ProviderFee), optI(r.ProviderNet), diff, intent, r.LastNote})
	}
	return t
}

func settlementTables(rep api.SettlementReport) []table {
	days := table{title: "Laporan pencairan", headers: []string{"Tanggal cair", "Penyedia", "Transaksi", "Seharusnya (POS)",
		"Kotor penyedia", "Biaya penyedia", "Diterima (bersih)", "Selisih", "Cocok", "Nominal beda", "Tidak ada di POS"}}
	for _, d := range rep.Days {
		days.rows = append(days.rows, []any{d.SettlementDate.Format(time.DateOnly), d.ProviderCode, d.Count, d.POSAmount, d.Gross, d.Fee,
			d.Net, d.Difference, d.Matched, d.AmountMismatch, d.MissingInPOS})
	}
	open := table{title: "Belum cair", headers: []string{"Penyedia", "Status", "Transaksi", "Nominal POS"}}
	for _, o := range rep.Open {
		open.rows = append(open.rows, []any{o.ProviderCode, statusLabel[o.Status], o.Count, o.Amount})
	}
	return []table{days, open}
}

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
		if i == 0 {
			if err := f.SetSheetName(f.GetSheetName(0), t.title); err != nil {
				return nil, err
			}
		} else if _, err := f.NewSheet(t.title); err != nil {
			return nil, err
		}
		for j, h := range t.headers {
			cell, _ := excelize.CoordinatesToCellName(j+1, 1)
			if err := f.SetCellStr(t.title, cell, h); err != nil {
				return nil, err
			}
		}
		last, _ := excelize.CoordinatesToCellName(len(t.headers), 1)
		_ = f.SetCellStyle(t.title, "A1", last, bold)
		for r, row := range t.rows {
			for j, v := range row {
				cell, _ := excelize.CoordinatesToCellName(j+1, r+2)
				switch x := v.(type) {
				case nil:
				case int64:
					if err := f.SetCellInt(t.title, cell, x); err != nil {
						return nil, err
					}
					_ = f.SetCellStyle(t.title, cell, cell, money)
				default:
					if err := f.SetCellStr(t.title, cell, fmt.Sprint(x)); err != nil {
						return nil, err
					}
				}
			}
		}
		lastCol, _ := excelize.ColumnNumberToName(len(t.headers))
		_ = f.SetColWidth(t.title, "A", lastCol, 18)
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

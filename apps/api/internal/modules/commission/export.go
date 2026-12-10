package commission

// Export of the report to .xlsx and .csv, same approach as the attendance recap and the sales reports:
// one table, the same figures as the JSON report. Money is written as whole rupiah numbers so a
// spreadsheet can add them. Nothing is paid by this file.

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"

	"pos/api/internal/modules/commission/api"
	"pos/api/internal/platform/apperr"
)

var (
	summaryHeaders = []string{"Nama", "Peran", "Jumlah pesanan", "Dasar penjualan", "Dasar refund", "Komisi didapat", "Komisi ditarik refund", "Komisi bersih"}
	detailHeaders  = []string{"Tanggal", "Nama", "Nomor pesanan", "Jenis", "Produk", "Dasar", "Persen", "Komisi"}
	roleNames      = map[string]string{"owner": "Pemilik", "manager": "Manajer", "supervisor": "Supervisor", "cashier": "Kasir"}
	kindNames      = map[string]string{"sale": "Penjualan", "refund": "Refund"}
)

// percent writes basis points as a percent: 250 -> "2.5", 1000 -> "10".
func percent(bp int32) string {
	s := fmt.Sprintf("%d.%02d", bp/100, bp%100)
	return strings.TrimSuffix(strings.TrimRight(s, "0"), ".")
}

func exportRows(r api.Report, detail bool) ([]string, [][]any) {
	if detail {
		rows := make([][]any, 0, len(r.Entries))
		for _, e := range r.Entries {
			rows = append(rows, []any{e.Date, e.StaffName, e.OrderNumber, kindNames[e.Kind], e.ProductName, e.BaseAmount, percent(e.RateBP), e.Amount})
		}
		return detailHeaders, rows
	}
	rows := make([][]any, 0, len(r.Rows)+1)
	for _, it := range r.Rows {
		role := roleNames[it.StaffRole]
		if role == "" {
			role = it.StaffRole
		}
		rows = append(rows, []any{it.StaffName, role, it.OrderCount, it.SalesBase, it.RefundBase, it.Earned, it.TakenBack, it.Commission})
	}
	t := r.Totals
	rows = append(rows, []any{"Total", "", t.OrderCount, t.SalesBase, t.RefundBase, t.Earned, t.TakenBack, t.Commission})
	return summaryHeaders, rows
}

// Export implements api.Service.
func (s *Service) Export(ctx context.Context, businessID uuid.UUID, q api.ReportQuery, format string) (api.File, error) {
	if format == "" {
		format = "xlsx"
	}
	if format != "xlsx" && format != "csv" {
		return api.File{}, apperr.ErrBadRequest.WithDetail("Format ekspor %q tidak dikenal; pilih xlsx atau csv.", format)
	}
	r, err := s.Report(ctx, businessID, q)
	if err != nil {
		return api.File{}, err
	}
	headers, rows := exportRows(r, q.Detail)
	name := fmt.Sprintf("komisi-%s-%s.%s", q.From, q.To, format)
	var buf bytes.Buffer
	if format == "csv" {
		w := csv.NewWriter(&buf)
		_ = w.Write(headers)
		for _, row := range rows {
			rec := make([]string, len(row))
			for i, c := range row {
				rec[i] = cell(c)
			}
			_ = w.Write(rec)
		}
		w.Flush()
		if err := w.Error(); err != nil {
			return api.File{}, err
		}
		return api.File{Data: buf.Bytes(), ContentType: "text/csv; charset=utf-8", FileName: name}, nil
	}
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	sheet := "Komisi staf"
	if err := f.SetSheetName("Sheet1", sheet); err != nil {
		return api.File{}, err
	}
	for i, h := range headers {
		ref, _ := excelize.CoordinatesToCellName(i+1, 1)
		if err := f.SetCellValue(sheet, ref, h); err != nil {
			return api.File{}, err
		}
	}
	for ri, row := range rows {
		for ci, c := range row {
			ref, _ := excelize.CoordinatesToCellName(ci+1, ri+2)
			if err := f.SetCellValue(sheet, ref, c); err != nil {
				return api.File{}, err
			}
		}
	}
	if err := f.Write(&buf); err != nil {
		return api.File{}, err
	}
	return api.File{Data: buf.Bytes(), ContentType: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", FileName: name}, nil
}

func cell(c any) string {
	switch v := c.(type) {
	case string:
		// A spreadsheet runs a cell that starts with these as a formula; a name never needs to.
		if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) { // same set as core/reports csvSafe
			return "'" + v
		}
		return v
	case int64:
		return strconv.FormatInt(v, 10)
	}
	return fmt.Sprint(c)
}

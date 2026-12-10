package attendance

// Export of the recap to .xlsx and .csv, the same approach as the sales reports (US-132): one table, the
// same figures as the JSON recap. Hours are written as numbers (minutes and decimal hours) so a
// spreadsheet can add them; no wage is computed.

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"

	"pos/api/internal/modules/attendance/api"
	"pos/api/internal/platform/apperr"
)

var exportHeaders = []string{
	"Nama", "Peran", "Hari terjadwal", "Hari hadir", "Hari tidak hadir", "Menit kerja", "Jam kerja",
	"Terlambat (kali)", "Menit terlambat", "Pulang cepat (kali)", "Menit pulang cepat", "Hari perlu dikoreksi",
	"Lembur (menit)", "Di luar radius (kali)", "Jarak terjauh (m)",
}

var roleNames = map[string]string{"owner": "Pemilik", "manager": "Manajer", "supervisor": "Supervisor", "cashier": "Kasir"}

func exportRows(r api.Recap) [][]any {
	rows := make([][]any, 0, len(r.Items))
	for _, it := range r.Items {
		role := roleNames[it.Staff.Role]
		if role == "" {
			role = it.Staff.Role
		}
		var far any = ""
		if it.MaxDistanceM != nil {
			far = int64(*it.MaxDistanceM)
		}
		rows = append(rows, []any{
			it.Staff.Name, role, int64(it.ScheduledDays), int64(it.DaysPresent), int64(it.AbsentDays), int64(it.WorkedMin),
			fmt.Sprintf("%.2f", float64(it.WorkedMin)/60), int64(it.LateCount), int64(it.LateMin), int64(it.EarlyCount),
			int64(it.EarlyMin), int64(it.NeedsFixDays), int64(it.OvertimeMin), int64(it.OutsideRadiusCount), far,
		})
	}
	return rows
}

// Export implements api.Service.
func (s *Service) Export(ctx context.Context, businessID uuid.UUID, from, to, format string, outlets []uuid.UUID) (api.File, error) {
	if format == "" {
		format = "xlsx"
	}
	if format != "xlsx" && format != "csv" {
		return api.File{}, apperr.ErrBadRequest.WithDetail("Format ekspor %q tidak dikenal; pilih xlsx atau csv.", format)
	}
	r, err := s.Recap(ctx, businessID, from, to, outlets)
	if err != nil {
		return api.File{}, err
	}
	rows := exportRows(r)
	name := fmt.Sprintf("rekap-absensi-%s-%s.%s", from, to, format)
	var buf bytes.Buffer
	if format == "csv" {
		w := csv.NewWriter(&buf)
		_ = w.Write(exportHeaders)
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
	sheet := "Rekap absensi"
	if err := f.SetSheetName("Sheet1", sheet); err != nil {
		return api.File{}, err
	}
	for i, h := range exportHeaders {
		ref, _ := excelize.CoordinatesToCellName(i+1, 1)
		if err := f.SetCellValue(sheet, ref, h); err != nil {
			return api.File{}, err
		}
	}
	for ri, row := range rows {
		for ci, c := range row {
			ref, _ := excelize.CoordinatesToCellName(ci+1, ri+2)
			v := c
			if ci == 6 { // hours as a number, not text
				v = float64(r.Items[ri].WorkedMin) / 60
			}
			if err := f.SetCellValue(sheet, ref, v); err != nil {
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

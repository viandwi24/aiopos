package sheetfile

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

// Table is one sheet of a file. A cell is a string, an int64 (rupiah or a count; shown with thousands
// separators in .xlsx) or nil (empty).
type Table struct {
	Title   string
	Headers []string
	Rows    [][]any
}

// csvSafe keeps a spreadsheet from reading text as a formula (CSV injection).
// A plus sign followed only by digits (an international phone number such as +628123456) is left alone: it cannot
// run anything, and a quote in front would break importing the file back.
func csvSafe(s string) string {
	if isPlusDigits(s) {
		return s
	}
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func isPlusDigits(s string) bool {
	if len(s) < 2 || s[0] != '+' {
		return false
	}
	for i := 1; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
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

// CSV writes the tables as UTF-8 CSV with a byte-order mark (Excel then reads accents right).
func CSV(tables ...Table) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString("\xef\xbb\xbf")
	w := csv.NewWriter(&buf)
	for i, t := range tables {
		if len(tables) > 1 {
			if i > 0 {
				_ = w.Write([]string{})
			}
			_ = w.Write([]string{t.Title})
		}
		_ = w.Write(t.Headers)
		for _, r := range t.Rows {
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

// XLSX writes one sheet per table. Text stays text (a phone number keeps its leading 0).
func XLSX(tables ...Table) ([]byte, error) {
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
		sheet := t.Title
		if i == 0 {
			if err := f.SetSheetName(f.GetSheetName(0), sheet); err != nil {
				return nil, err
			}
		} else if _, err := f.NewSheet(sheet); err != nil {
			return nil, err
		}
		for j, h := range t.Headers {
			cell, _ := excelize.CoordinatesToCellName(j+1, 1)
			if err := f.SetCellStr(sheet, cell, h); err != nil {
				return nil, err
			}
		}
		last, _ := excelize.CoordinatesToCellName(len(t.Headers), 1)
		_ = f.SetCellStyle(sheet, "A1", last, bold)
		for r, row := range t.Rows {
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
		lastCol, _ := excelize.ColumnNumberToName(len(t.Headers))
		_ = f.SetColWidth(sheet, "A", lastCol, 18)
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

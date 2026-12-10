package catalog

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/catalog/api"
	"pos/api/internal/core/catalog/store"
	"pos/api/internal/platform/sheetfile"
)

// Product export (PAR-05). One row per variant, in the columns of the import template plus id and
// status, so the owner can edit the file and import it back (ImportProducts, on_existing update_all).
// "stok awal" is left out: opening stock only applies to new variants, and current stock is read in
// Stok. The cost column is included: the route needs catalog.manage, which sees cost everywhere.

const (
	statusActive   = "aktif"
	statusArchived = "arsip"
)

// exportColumns is the header of the export. The import reads these names (importfile.go).
var exportColumns = []string{colID, colName, colVariant, colPrice, colCost, colCategory, colSKU, colBarcode, colTrack, colMinStock, colStatus}

func yesNo(b bool) string {
	if b {
		return "ya"
	}
	return "tidak"
}

// canonicalQty trims a numeric(12,3) text ("5.000") to the shortest form ("5"); "" stays "".
func canonicalQty(s string) string {
	if s == "" {
		return ""
	}
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	if s == "" || strings.HasPrefix(s, ".") {
		s = "0" + s
	}
	return s
}

// milliText writes thousandths as the shortest decimal ("12000" is 12, "500" is 0.5), the form the import reads.
func milliText(m int64) string {
	return canonicalQty(fmt.Sprintf("%d.%03d", m/1000, m%1000))
}

// unitCells are the unit columns of one export row, in the order of unitColumns; blank for a variant without units.
func unitCells(u api.ImportUnits) []any {
	cells := make([]any, 1+3*api.MaxImportUnits)
	if u.BaseUnit == "" {
		return cells
	}
	cells[0] = u.BaseUnit
	for i, x := range u.Units {
		cells[1+3*i], cells[2+3*i], cells[3+3*i] = x.Name, milliText(x.FactorMilli), x.Price
	}
	return cells
}

// ExportProducts implements api.Service.
func (s *Service) ExportProducts(ctx context.Context, in api.ExportRequest) ([]byte, string, string, error) {
	format := in.Format
	if format == "" {
		format = "xlsx"
	}
	if format != "xlsx" && format != "csv" {
		return nil, "", "", fieldErr("format", "invalid", "Pilih xlsx atau csv.")
	}
	var rows []store.ExportVariantsRow
	var unitData map[uuid.UUID]api.ImportUnits // nil: the module is off, no unit columns
	err := s.readTx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, biz uuid.UUID) error {
		var err error
		rows, err = q.ExportVariants(ctx, store.ExportVariantsParams{BusinessID: biz, IncludeArchived: in.IncludeArchived})
		if err != nil || s.units == nil {
			return err
		}
		on, err := s.units.Active(ctx, tx, biz)
		if err != nil || !on {
			return err
		}
		unitData, err = s.units.Export(ctx, tx, biz)
		return err
	})
	if err != nil {
		return nil, "", "", err
	}
	headers := exportColumns
	if unitData != nil {
		headers = append(append([]string{}, exportColumns...), unitColumns()...)
	}
	table := sheetfile.Table{Title: "Produk", Headers: headers, Rows: make([][]any, 0, len(rows))}
	for _, r := range rows {
		status := statusActive
		if r.ProductArchivedAt != nil || r.VariantArchivedAt != nil {
			status = statusArchived
		}
		var cost any
		if r.Cost.Valid {
			cost = r.Cost.Int64
		}
		var minStock any
		if r.MinStock != "" {
			minStock = canonicalQty(r.MinStock)
		}
		var barcode any
		if r.Barcode.Valid && r.Barcode.String != "" {
			barcode = r.Barcode.String
		}
		row := []any{
			r.VariantID.String(), r.ProductName, r.VariantName, r.Price, cost, r.CategoryName, r.Sku, barcode,
			yesNo(r.TrackStock), minStock, status,
		}
		if unitData != nil {
			row = append(row, unitCells(unitData[r.VariantID])...)
		}
		table.Rows = append(table.Rows, row)
	}
	name := "produk-" + time.Now().UTC().Format("20060102")
	if format == "csv" {
		data, err := sheetfile.CSV(table)
		return data, "text/csv; charset=utf-8", name + ".csv", err
	}
	data, err := sheetfile.XLSX(table)
	return data, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", name + ".xlsx", err
}

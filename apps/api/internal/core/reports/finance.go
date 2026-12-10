package reports

// Simple finance (PAR-03, docs/specs/finance.md): the finance book, the profit and loss report and the
// stock value. Entries are never updated or deleted; every write is an insert in one tenant
// transaction with its audit line and its event.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/reports/api"
	"pos/api/internal/core/reports/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/events"
	"pos/api/internal/platform/tenant"
)

var _ api.Finance = (*Service)(nil)

const (
	maxNote       = 300
	maxCategory   = 60
	exportMaxRows = 50000
)

// Problem codes of the finance book (docs/specs/finance.md).
var (
	errBadAmount    = apperr.ErrValidation.WithField("amount", "invalid_amount", "Jumlah harus lebih dari 0 rupiah.")
	errPastDay      = apperr.ErrValidation.WithField("occurred_on", "too_old", "Tanggal tidak boleh sebelum 1 Januari 2000.")
	errFutureDay    = apperr.ErrValidation.WithField("occurred_on", "future_date", "Tanggal tidak boleh di masa depan.")
	errNoCategory   = apperr.ErrValidation.WithField("category_id", "unknown_category", "Kategori tidak ditemukan atau sudah diarsipkan.")
	errNoReason     = apperr.ErrValidation.WithField("reason", "reason_required", "Alasan pembatalan wajib diisi.")
	errNoOutlet     = apperr.ErrValidation.WithField("outlet_id", "unknown_outlet", "Outlet tidak ditemukan atau sudah diarsipkan.")
	errNoBusinessWD = apperr.ErrValidation.WithField("outlet_id", "outlet_required", "Pilih outlet; akunmu dibatasi ke sebagian outlet.")
)

func pgDate(day string) (pgtype.Date, error) {
	t, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return pgtype.Date{}, apperr.ErrBadRequest.WithDetail("%q bukan tanggal YYYY-MM-DD", day)
	}
	return pgtype.Date{Time: t, Valid: true}, nil
}

func dayText(d pgtype.Date) string { return d.Time.Format(time.DateOnly) }

func toCategory(id uuid.UUID, name, kind string, archived bool) api.Category {
	return api.Category{ID: id, Name: name, Kind: kind, Archived: archived}
}

// Categories implements api.Finance.
func (s *Service) Categories(ctx context.Context, businessID uuid.UUID, includeArchived bool) ([]api.Category, error) {
	var out []api.Category
	ctx = tenant.WithBusiness(ctx, businessID)
	err := s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := store.New(tx).ListFinanceCategories(ctx, store.ListFinanceCategoriesParams{BusinessID: businessID, IncludeArchived: includeArchived})
		if err != nil {
			return fmt.Errorf("list finance categories: %w", err)
		}
		out = make([]api.Category, 0, len(rows))
		for _, r := range rows {
			out = append(out, toCategory(r.ID, r.Name, r.Kind, r.Archived))
		}
		return nil
	})
	return out, err
}

// CreateCategory implements api.Finance.
func (s *Service) CreateCategory(ctx context.Context, businessID uuid.UUID, a api.Actor, id uuid.UUID, name, kind string) (api.Category, error) {
	name = strings.TrimSpace(name)
	switch {
	case id == uuid.Nil:
		return api.Category{}, apperr.ErrBadRequest.WithDetail("id kategori wajib (UUID dari klien).")
	case name == "" || len([]rune(name)) > maxCategory:
		return api.Category{}, apperr.ErrValidation.WithField("name", "invalid_name", fmt.Sprintf("Nama kategori 1 sampai %d karakter.", maxCategory))
	case kind != api.KindIncome && kind != api.KindExpense:
		return api.Category{}, apperr.ErrValidation.WithField("kind", "invalid_kind", "Jenis harus income atau expense.")
	}
	var out api.Category
	ctx = tenant.WithBusiness(ctx, businessID)
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		if _, err := q.InsertFinanceCategory(ctx, store.InsertFinanceCategoryParams{ID: id, BusinessID: businessID, Name: name, Kind: kind}); err != nil {
			if !errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("insert finance category: %w", err)
			}
			// Nothing written: the id was sent before (a replay) or the name is taken.
			c, gerr := q.GetFinanceCategory(ctx, store.GetFinanceCategoryParams{BusinessID: businessID, ID: id})
			if gerr != nil {
				return apperr.ErrConflict.WithDetail("Nama kategori %q sudah dipakai.", name)
			}
			out = toCategory(c.ID, c.Name, c.Kind, c.Archived)
			return nil
		}
		data, _ := json.Marshal(map[string]any{"name": name, "kind": kind})
		if err := q.InsertFinanceAudit(ctx, store.InsertFinanceAuditParams{
			BusinessID: businessID, ActorMembershipID: a.MembershipID, Action: "finance.category_created",
			TargetType: pgtype.Text{String: "finance_category", Valid: true}, TargetID: uuid.NullUUID{UUID: id, Valid: true}, Data: data,
		}); err != nil {
			return fmt.Errorf("audit finance category: %w", err)
		}
		out = toCategory(id, name, kind, false)
		return nil
	})
	return out, err
}

func toEntry(r store.GetFinanceEntryRow) api.Entry {
	return entryOf(r.ID, r.OutletID, r.OutletName, r.Kind, r.CategoryID, r.CategoryName, r.Amount, r.OccurredOn, r.Note,
		r.CreatedBy, r.CreatedByName, r.VoidsEntryID, r.VoidedByEntryID, r.CreatedAt)
}

func entryOf(id uuid.UUID, outlet uuid.NullUUID, outletName, kind string, cat uuid.UUID, catName string, amount int64, day pgtype.Date,
	note string, by uuid.NullUUID, byName string, voids, voidedBy uuid.NullUUID, at time.Time) api.Entry {
	e := api.Entry{
		ID: id, OutletID: idPtr(outlet), OutletName: outletName, Kind: kind, CategoryID: cat, CategoryName: catName,
		Amount: amount, OccurredOn: dayText(day), Note: note, VoidsEntryID: idPtr(voids), VoidedByEntryID: idPtr(voidedBy), CreatedAt: at,
	}
	if by.Valid {
		e.CreatedBy = &api.Person{ID: by.UUID, Name: byName}
	}
	return e
}

// today is the local day of the business now.
func (s *Service) today(ctx context.Context, tx pgx.Tx) (time.Time, error) {
	tz, err := s.business.Timezone(ctx, tx)
	if err != nil {
		return time.Time{}, err
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return time.Time{}, fmt.Errorf("business time zone %q: %w", tz, err)
	}
	n := s.now().In(loc)
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC), nil
}

// minEntryDay is the earliest day an entry may be dated; entries are append-only, so a nonsense date could never be removed.
var minEntryDay = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

func isUnique(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23505"
}

// RecordEntry implements api.Finance.
func (s *Service) RecordEntry(ctx context.Context, businessID uuid.UUID, a api.Actor, in api.EntryInput) (api.Entry, error) {
	if in.ID == uuid.Nil {
		return api.Entry{}, apperr.ErrBadRequest.WithDetail("id entri wajib (UUIDv7 dari klien).")
	}
	if in.Amount <= 0 || in.Amount > api.MaxEntryAmount {
		return api.Entry{}, errBadAmount
	}
	note := strings.TrimSpace(in.Note)
	if len([]rune(note)) > maxNote {
		return api.Entry{}, apperr.ErrValidation.WithField("note", "note_too_long", fmt.Sprintf("Catatan paling panjang %d karakter.", maxNote))
	}
	day, err := pgDate(in.OccurredOn)
	if err != nil {
		return api.Entry{}, err
	}
	if in.OutletID == nil {
		if !a.Scope.All() {
			return api.Entry{}, errNoBusinessWD
		}
	} else if err := a.Scope.Check(*in.OutletID); err != nil {
		return api.Entry{}, err
	}
	var out api.Entry
	ctx = tenant.WithBusiness(ctx, businessID)
	err = s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		today, err := s.today(ctx, tx)
		if err != nil {
			return err
		}
		if day.Time.After(today) {
			return errFutureDay
		}
		if day.Time.Before(minEntryDay) {
			return errPastDay
		}
		cat, err := q.GetFinanceCategory(ctx, store.GetFinanceCategoryParams{BusinessID: businessID, ID: in.CategoryID})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && cat.Archived) {
			return errNoCategory
		}
		if err != nil {
			return fmt.Errorf("get finance category: %w", err)
		}
		if in.OutletID != nil {
			outs, err := q.ReportOutlets(ctx, store.ReportOutletsParams{BusinessID: businessID, OutletIds: []uuid.UUID{*in.OutletID}})
			if err != nil {
				return fmt.Errorf("check outlet: %w", err)
			}
			if len(outs) == 0 || outs[0].Archived {
				return errNoOutlet
			}
		}
		if _, err := q.InsertFinanceEntry(ctx, store.InsertFinanceEntryParams{
			ID: in.ID, BusinessID: businessID, OutletID: nullID(in.OutletID), Kind: cat.Kind, CategoryID: cat.ID,
			Amount: in.Amount, OccurredOn: day, Note: note, CreatedBy: a.MembershipID,
		}); err != nil {
			if errors.Is(err, pgx.ErrNoRows) { // the id was written before: a replay returns the stored entry
				return s.loadEntry(ctx, q, businessID, in.ID, &out)
			}
			return fmt.Errorf("insert finance entry: %w", err)
		}
		if err := s.afterWrite(ctx, tx, q, businessID, a, in.ID, "finance.entry_recorded", &out); err != nil {
			return err
		}
		return nil
	})
	return out, err
}

func (s *Service) loadEntry(ctx context.Context, q *store.Queries, businessID, id uuid.UUID, out *api.Entry) error {
	r, err := q.GetFinanceEntry(ctx, store.GetFinanceEntryParams{BusinessID: businessID, ID: id})
	if err != nil {
		return fmt.Errorf("get finance entry: %w", err)
	}
	*out = toEntry(r)
	return nil
}

// afterWrite reads the row just written, then writes its audit line and publishes the event, in the
// transaction of the write.
func (s *Service) afterWrite(ctx context.Context, tx pgx.Tx, q *store.Queries, businessID uuid.UUID, a api.Actor, id uuid.UUID, action string, out *api.Entry) error {
	if err := s.loadEntry(ctx, q, businessID, id, out); err != nil {
		return err
	}
	e := *out
	data, _ := json.Marshal(map[string]any{
		"kind": e.Kind, "category_id": e.CategoryID, "amount": e.Amount, "occurred_on": e.OccurredOn,
		"outlet_id": e.OutletID, "voids_entry_id": e.VoidsEntryID,
	})
	if err := q.InsertFinanceAudit(ctx, store.InsertFinanceAuditParams{
		BusinessID: businessID, ActorMembershipID: a.MembershipID, Action: action,
		TargetType: pgtype.Text{String: "finance_entry", Valid: true}, TargetID: uuid.NullUUID{UUID: id, Valid: true}, Data: data,
	}); err != nil {
		return fmt.Errorf("audit finance entry: %w", err)
	}
	ev, err := events.New(api.EventEntryRecorded, businessID, map[string]any{
		"entry_id": e.ID, "kind": e.Kind, "category_id": e.CategoryID, "amount": e.Amount, "occurred_on": e.OccurredOn,
		"voids_entry_id": e.VoidsEntryID, "outlet_id": e.OutletID,
	})
	if err != nil {
		return err
	}
	ev.OutletID, ev.ActorID = nullID(e.OutletID), a.MembershipID
	return events.Publish(ctx, tx, ev)
}

// VoidEntry implements api.Finance.
func (s *Service) VoidEntry(ctx context.Context, businessID uuid.UUID, a api.Actor, id uuid.UUID, in api.VoidInput) (api.Entry, error) {
	reason := strings.TrimSpace(in.Reason)
	if in.ID == uuid.Nil {
		return api.Entry{}, apperr.ErrBadRequest.WithDetail("id entri pembalik wajib (UUIDv7 dari klien).")
	}
	if reason == "" {
		return api.Entry{}, errNoReason
	}
	if len([]rune(reason)) > maxNote {
		return api.Entry{}, apperr.ErrValidation.WithField("reason", "note_too_long", fmt.Sprintf("Alasan paling panjang %d karakter.", maxNote))
	}
	var out api.Entry
	ctx = tenant.WithBusiness(ctx, businessID)
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		orig, err := q.GetFinanceEntry(ctx, store.GetFinanceEntryParams{BusinessID: businessID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.ErrNotFound.WithDetail("Entri keuangan tidak ditemukan.")
		}
		if err != nil {
			return fmt.Errorf("get finance entry: %w", err)
		}
		// An entry of an outlet outside the actor's scope does not exist for them; so does a business-wide one.
		if !a.Scope.All() && (!orig.OutletID.Valid || !a.Scope.Allows(orig.OutletID.UUID)) {
			return apperr.ErrNotFound.WithDetail("Entri keuangan tidak ditemukan.")
		}
		if orig.VoidsEntryID.Valid {
			return apperr.ErrConflict.WithDetail("Entri pembalik tidak bisa dibatalkan lagi; catat entri baru bila perlu.")
		}
		if orig.VoidedByEntryID.Valid {
			if orig.VoidedByEntryID.UUID == in.ID { // the same request again
				return s.loadEntry(ctx, q, businessID, in.ID, &out)
			}
			return apperr.ErrConflict.WithDetail("Entri ini sudah dibatalkan.")
		}
		if _, err := q.InsertFinanceEntry(ctx, store.InsertFinanceEntryParams{
			ID: in.ID, BusinessID: businessID, OutletID: orig.OutletID, Kind: orig.Kind, CategoryID: orig.CategoryID,
			Amount: orig.Amount, OccurredOn: orig.OccurredOn, Note: reason, CreatedBy: a.MembershipID,
			VoidsEntryID: uuid.NullUUID{UUID: id, Valid: true},
		}); err != nil {
			switch {
			case errors.Is(err, pgx.ErrNoRows):
				return apperr.ErrConflict.WithDetail("ID entri pembalik sudah dipakai.")
			case isUnique(err):
				return apperr.ErrConflict.WithDetail("Entri ini sudah dibatalkan.")
			}
			return fmt.Errorf("insert reversing finance entry: %w", err)
		}
		return s.afterWrite(ctx, tx, q, businessID, a, in.ID, "finance.entry_voided", &out)
	})
	return out, err
}

// Entries implements api.Finance.
func (s *Service) Entries(ctx context.Context, businessID uuid.UUID, q api.EntryQuery) (api.EntryPage, error) {
	if q.From == "" || q.To == "" {
		return api.EntryPage{}, apperr.ErrBadRequest.WithDetail("from dan to wajib diisi.")
	}
	from, err := pgDate(q.From)
	if err != nil {
		return api.EntryPage{}, err
	}
	to, err := pgDate(q.To)
	if err != nil {
		return api.EntryPage{}, err
	}
	if to.Time.Before(from.Time) {
		return api.EntryPage{}, apperr.ErrBadRequest.WithDetail("from tidak boleh setelah to")
	}
	if to.Time.After(from.Time.AddDate(0, 0, api.MaxRangeDays-1)) {
		return api.EntryPage{}, apperr.ErrBadRequest.WithDetail("rentang paling lama %d hari", api.MaxRangeDays)
	}
	if err := oneOf(q.Kind, []string{api.KindIncome, api.KindExpense}, "kind"); err != nil {
		return api.EntryPage{}, err
	}
	p := store.ListFinanceEntriesParams{
		BusinessID: businessID, FromDay: from, ToDay: to, OutletIds: q.Outlets, Kind: optText(q.Kind),
		CategoryID: nullID(q.CategoryID), MaxRows: pageSize(q.Limit) + 1,
	}
	if q.Cursor != "" {
		day, idText, ok := strings.Cut(q.Cursor, "_")
		id, perr := uuid.Parse(idText)
		d, derr := pgDate(day)
		if !ok || perr != nil || derr != nil {
			return api.EntryPage{}, apperr.ErrBadRequest.WithDetail("cursor tidak dikenal")
		}
		p.CursorDay, p.CursorID = d, uuid.NullUUID{UUID: id, Valid: true}
	}
	var out api.EntryPage
	ctx = tenant.WithBusiness(ctx, businessID)
	err = s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := store.New(tx).ListFinanceEntries(ctx, p)
		if err != nil {
			return fmt.Errorf("list finance entries: %w", err)
		}
		limit := int(p.MaxRows) - 1
		if len(rows) > limit {
			last := rows[limit-1]
			out.NextCursor = dayText(last.OccurredOn) + "_" + last.ID.String()
			rows = rows[:limit]
		}
		out.Items = make([]api.Entry, 0, len(rows))
		for _, r := range rows {
			out.Items = append(out.Items, entryOf(r.ID, r.OutletID, r.OutletName, r.Kind, r.CategoryID, r.CategoryName, r.Amount, r.OccurredOn,
				r.Note, r.CreatedBy, r.CreatedByName, r.VoidsEntryID, r.VoidedByEntryID, r.CreatedAt))
		}
		return nil
	})
	return out, err
}

// ProfitLoss implements api.Finance.
func (s *Service) ProfitLoss(ctx context.Context, businessID uuid.UUID, sq api.SalesQuery) (api.ProfitLoss, error) {
	var out api.ProfitLoss
	h, err := s.inRange(ctx, businessID, sq.From, sq.To, sq.Outlets, func(ctx context.Context, q *store.Queries, w window) error {
		// Net sales and gross profit come from the same queries as SalesSummary, so the reports agree.
		t, err := q.SalesTotals(ctx, store.SalesTotalsParams{BusinessID: businessID, FromTs: &w.from, ToTs: &w.to, OutletIds: sq.Outlets})
		if err != nil {
			return fmt.Errorf("sales totals: %w", err)
		}
		out.NetSales = t.GrossSales - t.Discounts - t.Refunds - t.TaxInsidePrice
		_, _, totals, err := productRows(ctx, q, businessID, w, sq.Outlets, sq.ShowProfit)
		if err != nil {
			return err
		}
		out.LinesWithoutCost = totals.LinesWithoutCost
		from, _ := pgDate(sq.From)
		to, _ := pgDate(sq.To)
		cats, err := q.FinanceByCategory(ctx, store.FinanceByCategoryParams{BusinessID: businessID, FromDay: from, ToDay: to, OutletIds: sq.Outlets})
		if err != nil {
			return fmt.Errorf("finance by category: %w", err)
		}
		out.Expenses, out.Income = []api.CategoryTotal{}, []api.CategoryTotal{}
		for _, c := range cats {
			ct := api.CategoryTotal{CategoryID: c.CategoryID, CategoryName: c.CategoryName, Net: c.Net, EntryCount: c.EntryCount}
			if c.Kind == api.KindExpense {
				out.Expenses = append(out.Expenses, ct)
				out.OtherExpenses += c.Net
			} else {
				out.Income = append(out.Income, ct)
				out.OtherIncome += c.Net
			}
		}
		if !sq.ShowProfit {
			out.GrossProfitHidden = api.ProfitHiddenPermission
			return nil
		}
		cogs, err := q.CostOfGoodsSold(ctx, store.CostOfGoodsSoldParams{BusinessID: businessID, FromTs: &w.from, ToTs: &w.to, OutletIds: sq.Outlets})
		if err != nil {
			return fmt.Errorf("cost of goods sold: %w", err)
		}
		var gross int64
		if totals.GrossProfit != nil {
			gross = *totals.GrossProfit
		}
		without, err := q.SalesWithoutCost(ctx, store.SalesWithoutCostParams{BusinessID: businessID, FromTs: &w.from, ToTs: &w.to, OutletIds: sq.Outlets})
		if err != nil {
			return fmt.Errorf("sales without cost: %w", err)
		}
		net := gross - out.OtherExpenses + out.OtherIncome
		out.Cogs, out.GrossProfit, out.SalesWithoutCost, out.NetProfit = &cogs, &gross, &without, &net
		return nil
	})
	out.From, out.To, out.Timezone, out.DevicesNotSynced = h.From, h.To, h.Timezone, h.DevicesNotSynced
	return out, err
}

// StockValue implements api.Finance.
func (s *Service) StockValue(ctx context.Context, businessID uuid.UUID, sq api.SalesQuery) (api.StockValue, error) {
	out := api.StockValue{AsOf: s.now().UTC(), Rows: []api.StockValueRow{}}
	ctx = tenant.WithBusiness(ctx, businessID)
	err := s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := store.New(tx).StockValueRows(ctx, store.StockValueRowsParams{BusinessID: businessID, OutletIds: sq.Outlets})
		if err != nil {
			return fmt.Errorf("stock value: %w", err)
		}
		var total int64
		for _, r := range rows {
			row := api.StockValueRow{
				OutletID: r.OutletID, OutletName: r.OutletName, VariantID: r.VariantID, ProductID: r.ProductID,
				ProductName: r.ProductName, VariantName: r.VariantName, SKU: r.Sku, OnHand: trimDecimal(r.OnHand), HasCost: r.HasCost,
			}
			if !r.HasCost {
				out.VariantsWithoutCost++
			}
			if sq.ShowProfit {
				row.Cost, row.Value = i8(r.Cost), &r.Value
				total += r.Value
			}
			out.Rows = append(out.Rows, row)
		}
		if sq.ShowProfit {
			out.Total = &total
		}
		return nil
	})
	return out, err
}

func entryTables(items []api.Entry) []table {
	rows := make([][]any, 0, len(items))
	for _, e := range items {
		kind, status := "Pengeluaran", ""
		if e.Kind == api.KindIncome {
			kind = "Pemasukan"
		}
		amount := e.Amount
		switch {
		case e.VoidsEntryID != nil:
			status, amount = "Pembalik", -amount
		case e.VoidedByEntryID != nil:
			status = "Dibatalkan"
		}
		by := ""
		if e.CreatedBy != nil {
			by = e.CreatedBy.Name
		}
		outlet := e.OutletName
		if outlet == "" {
			outlet = "Seluruh usaha"
		}
		rows = append(rows, []any{e.OccurredOn, kind, e.CategoryName, outlet, amount, e.Note, by, status})
	}
	return []table{{title: "Keuangan", headers: []string{"Tanggal", "Jenis", "Kategori", "Outlet", "Jumlah", "Catatan", "Dicatat oleh", "Status"}, rows: rows}}
}

// ExportEntries implements api.Finance.
func (s *Service) ExportEntries(ctx context.Context, businessID uuid.UUID, format string, q api.EntryQuery) (api.ExportFile, error) {
	if format == "" {
		format = "xlsx"
	}
	if format != "xlsx" && format != "csv" {
		return api.ExportFile{}, apperr.ErrBadRequest.WithDetail("Format ekspor %q tidak dikenal; pilih xlsx atau csv.", format)
	}
	var all []api.Entry
	q.Limit = api.MaxPage
	for len(all) < exportMaxRows {
		page, err := s.Entries(ctx, businessID, q)
		if err != nil {
			return api.ExportFile{}, err
		}
		all = append(all, page.Items...)
		if page.NextCursor == "" {
			break
		}
		q.Cursor = page.NextCursor
	}
	tables := entryTables(all)
	name := fmt.Sprintf("keuangan-%s-%s.%s", q.From, q.To, format)
	if format == "csv" {
		data, err := writeCSV(tables)
		return api.ExportFile{Data: data, ContentType: "text/csv; charset=utf-8", FileName: name}, err
	}
	data, err := writeXLSX(tables)
	return api.ExportFile{Data: data, ContentType: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", FileName: name}, err
}

func profitLossTables(r api.ProfitLoss) []table {
	rows := [][]any{
		{"Dari", r.From}, {"Sampai", r.To}, {"Zona waktu", r.Timezone},
		{"Penjualan bersih", r.NetSales}, {"HPP (harga pokok)", optInt(r.Cogs)}, {"Laba kotor", optInt(r.GrossProfit)},
		{"Penjualan tanpa harga modal", optInt(r.SalesWithoutCost)}, {"Baris tanpa harga modal", r.LinesWithoutCost},
		{"Pengeluaran lain", r.OtherExpenses}, {"Pemasukan lain", r.OtherIncome}, {"Laba bersih", optInt(r.NetProfit)},
	}
	cat := func(title string, in []api.CategoryTotal) table {
		t := table{title: title, headers: []string{"Kategori", "Jumlah", "Jumlah entri"}}
		for _, c := range in {
			t.rows = append(t.rows, []any{c.CategoryName, c.Net, c.EntryCount})
		}
		return t
	}
	return []table{
		{title: "Laba Rugi", headers: []string{"Keterangan", "Nilai"}, rows: rows},
		cat("Pengeluaran lain", r.Expenses), cat("Pemasukan lain", r.Income),
	}
}

func stockValueTables(r api.StockValue) []table {
	t := table{title: "Nilai persediaan", headers: []string{"Produk", "Varian", "SKU", "Outlet", "Stok", "Modal", "Nilai", "Catatan"}}
	for _, x := range r.Rows {
		note := ""
		if !x.HasCost {
			note = "Tanpa harga modal"
		}
		t.rows = append(t.rows, []any{x.ProductName, x.VariantName, x.SKU, x.OutletName, x.OnHand, optInt(x.Cost), optInt(x.Value), note})
	}
	t.rows = append(t.rows, []any{"Total", nil, nil, nil, nil, nil, optInt(r.Total), nil})
	return []table{t}
}

package accounting

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/modules/accounting/api"
	"pos/api/internal/modules/accounting/store"
)

func checkRange(from, to time.Time) error {
	if from.IsZero() || to.IsZero() || to.Before(from) {
		return api.ErrBadRange.WithDetail("Tanggal akhir harus sama atau setelah tanggal awal.")
	}
	if to.Sub(from) > time.Duration(api.MaxRangeDays)*24*time.Hour {
		return api.ErrBadRange.WithDetail("Rentang paling lama %d hari.", api.MaxRangeDays)
	}
	return nil
}

func nullUUID(id *uuid.UUID) uuid.NullUUID {
	if id == nil {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: *id, Valid: true}
}

func dayPtr(t time.Time) *time.Time {
	d := dateOf(t)
	return &d
}

// naturalSign is +1 for accounts that grow with a debit (asset, cogs, expense) and -1 for those that
// grow with a credit (liability, equity, revenue).
func naturalSign(typ string) int64 {
	switch typ {
	case api.TypeAsset, api.TypeCOGS, api.TypeExpense:
		return 1
	}
	return -1
}

// Journal implements api.Service.
func (s *Service) Journal(ctx context.Context, businessID uuid.UUID, f api.JournalFilter) (api.JournalPage, error) {
	if err := checkRange(f.From, f.To); err != nil {
		return api.JournalPage{}, err
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, api.MaxJournalPage)
	offset := max(f.Offset, 0)
	page := api.JournalPage{Items: []api.Entry{}}
	err := s.read(ctx, businessID, func(q *store.Queries, _ *books) error {
		src := pgtype.Text{String: f.SourceType, Valid: f.SourceType != ""}
		rows, err := q.JournalEntries(ctx, store.JournalEntriesParams{
			BusinessID: businessID, FromDate: dateOf(f.From), ToDate: dateOf(f.To), OutletID: nullUUID(f.OutletID),
			SourceType: src, AccountID: nullUUID(f.AccountID), SkipRows: int32(offset), MaxRows: int32(limit),
		})
		if err != nil {
			return fmt.Errorf("accounting: journal: %w", err)
		}
		if page.Total, err = q.JournalCount(ctx, store.JournalCountParams{
			BusinessID: businessID, FromDate: dateOf(f.From), ToDate: dateOf(f.To), OutletID: nullUUID(f.OutletID),
			SourceType: src, AccountID: nullUUID(f.AccountID),
		}); err != nil {
			return fmt.Errorf("accounting: journal count: %w", err)
		}
		ids := make([]uuid.UUID, 0, len(rows))
		for _, r := range rows {
			ids = append(ids, r.ID)
		}
		lines, err := q.LinesOfEntries(ctx, store.LinesOfEntriesParams{BusinessID: businessID, EntryIds: ids})
		if err != nil {
			return fmt.Errorf("accounting: journal lines: %w", err)
		}
		byEntry := map[uuid.UUID][]api.EntryLine{}
		totals := map[uuid.UUID]int64{}
		for _, l := range lines {
			byEntry[l.EntryID] = append(byEntry[l.EntryID], api.EntryLine{LineNo: int(l.LineNo), AccountID: l.AccountID,
				AccountCode: l.AccountCode, AccountName: l.AccountName, Debit: l.Debit, Credit: l.Credit, Memo: l.Memo})
			totals[l.EntryID] += l.Debit
		}
		for _, r := range rows {
			ls := byEntry[r.ID]
			if ls == nil {
				ls = []api.EntryLine{}
			}
			page.Items = append(page.Items, api.Entry{
				ID: r.ID, OutletID: r.OutletID, Date: asDate(r.EntryDate), OccurredAt: r.OccurredAt, SourceType: r.SourceType,
				SourceID: r.SourceID, Kind: r.Kind, ReversesID: r.ReversesEntryID, Memo: r.Memo, Total: totals[r.ID], Lines: ls,
			})
		}
		return nil
	})
	return page, err
}

// Ledger implements api.Service.
func (s *Service) Ledger(ctx context.Context, businessID, accountID uuid.UUID, from, to time.Time, outlet *uuid.UUID, limit, offset int) (api.Ledger, error) {
	if err := checkRange(from, to); err != nil {
		return api.Ledger{}, err
	}
	limit = min(max(limit, 1), api.MaxLedgerPage)
	offset = max(offset, 0)
	out := api.Ledger{From: dateOf(from), To: dateOf(to), Lines: []api.LedgerLine{}}
	err := s.read(ctx, businessID, func(q *store.Queries, _ *books) error {
		acc, err := q.GetAccount(ctx, store.GetAccountParams{BusinessID: businessID, ID: accountID})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("accounting: account %s: %w", accountID, err)
		}
		out.Account = toAccount(acc.ID, acc.Code, acc.Name, acc.Type, acc.SystemKey.String, acc.ArchivedAt != nil)
		sign := naturalSign(acc.Type)
		open, err := q.LedgerOpening(ctx, store.LedgerOpeningParams{BusinessID: businessID, AccountID: accountID, FromDate: dateOf(from), OutletID: nullUUID(outlet)})
		if err != nil {
			return fmt.Errorf("accounting: opening of %s: %w", accountID, err)
		}
		openNet := open.Debit - open.Credit
		out.Opening = sign * openNet
		totals, err := q.AccountTotals(ctx, store.AccountTotalsParams{BusinessID: businessID, FromDate: dayPtr(from), ToDate: dayPtr(to), OutletID: nullUUID(outlet)})
		if err != nil {
			return fmt.Errorf("accounting: totals: %w", err)
		}
		for _, t := range totals {
			if t.ID == accountID {
				out.Debit, out.Credit = t.Debit, t.Credit
			}
		}
		out.Closing = sign * (openNet + out.Debit - out.Credit)
		if out.Total, err = q.LedgerLineCount(ctx, store.LedgerLineCountParams{BusinessID: businessID, AccountID: accountID, FromDate: dateOf(from), ToDate: dateOf(to), OutletID: nullUUID(outlet)}); err != nil {
			return fmt.Errorf("accounting: ledger count: %w", err)
		}
		rows, err := q.LedgerLines(ctx, store.LedgerLinesParams{
			BusinessID: businessID, AccountID: accountID, FromDate: dateOf(from), ToDate: dateOf(to), OutletID: nullUUID(outlet),
			SkipRows: int32(offset), MaxRows: int32(limit),
		})
		if err != nil {
			return fmt.Errorf("accounting: ledger: %w", err)
		}
		for _, r := range rows {
			memo := r.EntryMemo
			if r.LineMemo != "" {
				memo += " - " + r.LineMemo
			}
			out.Lines = append(out.Lines, api.LedgerLine{EntryID: r.EntryID, Date: asDate(r.EntryDate), SourceType: r.SourceType, Kind: r.Kind,
				Memo: memo, Debit: r.Debit, Credit: r.Credit, Balance: sign * (openNet + r.Running)})
		}
		return nil
	})
	return out, err
}

// ProfitLoss implements api.Service. Revenue is credit minus debit, so discounts and returns (debit
// balances on revenue accounts) come out negative and NetSales is what the core sales summary calls
// net_sales. Cost of goods and expenses are debit minus credit.
func (s *Service) ProfitLoss(ctx context.Context, businessID uuid.UUID, from, to time.Time, outlet *uuid.UUID) (api.ProfitLoss, error) {
	if err := checkRange(from, to); err != nil {
		return api.ProfitLoss{}, err
	}
	out := api.ProfitLoss{From: dateOf(from), To: dateOf(to), Revenue: []api.ReportRow{}, COGS: []api.ReportRow{}, Expenses: []api.ReportRow{}}
	err := s.read(ctx, businessID, func(q *store.Queries, _ *books) error {
		rows, err := q.AccountTotals(ctx, store.AccountTotalsParams{BusinessID: businessID, FromDate: dayPtr(from), ToDate: dayPtr(to), OutletID: nullUUID(outlet)})
		if err != nil {
			return fmt.Errorf("accounting: totals: %w", err)
		}
		for _, r := range rows {
			amount := r.Debit - r.Credit
			row := api.ReportRow{AccountID: r.ID, Code: r.Code, Name: r.Name, SystemKey: r.SystemKey.String}
			// An account with no movement is listed only when the report is about it (the sales lines).
			shown := amount != 0 || r.SystemKey.String == api.KeySales || r.SystemKey.String == api.KeyCOGS
			switch r.Type {
			case api.TypeRevenue:
				row.Amount = -amount
				out.TotalRevenue += row.Amount
				switch r.SystemKey.String {
				case api.KeySales, api.KeyDiscount, api.KeyReturns:
					out.NetSales += row.Amount
				}
				if shown || r.SystemKey.String == api.KeyDiscount || r.SystemKey.String == api.KeyReturns {
					out.Revenue = append(out.Revenue, row)
				}
			case api.TypeCOGS:
				row.Amount = amount
				out.TotalCOGS += amount
				if shown {
					out.COGS = append(out.COGS, row)
				}
			case api.TypeExpense:
				row.Amount = amount
				out.TotalExpenses += amount
				if shown {
					out.Expenses = append(out.Expenses, row)
				}
			}
		}
		out.GrossProfit = out.TotalRevenue - out.TotalCOGS
		out.NetProfit = out.GrossProfit - out.TotalExpenses
		return nil
	})
	return out, err
}

// BalanceSheet implements api.Service.
func (s *Service) BalanceSheet(ctx context.Context, businessID uuid.UUID, asOf time.Time, outlet *uuid.UUID) (api.BalanceSheet, error) {
	if asOf.IsZero() {
		return api.BalanceSheet{}, api.ErrBadRange.WithDetail("Tanggal neraca wajib diisi.")
	}
	out := api.BalanceSheet{AsOf: dateOf(asOf), Assets: []api.ReportRow{}, Liabilities: []api.ReportRow{}, Equity: []api.ReportRow{}}
	err := s.read(ctx, businessID, func(q *store.Queries, _ *books) error {
		rows, err := q.AccountTotals(ctx, store.AccountTotalsParams{BusinessID: businessID, ToDate: dayPtr(asOf), OutletID: nullUUID(outlet)})
		if err != nil {
			return fmt.Errorf("accounting: totals: %w", err)
		}
		for _, r := range rows {
			net := r.Debit - r.Credit
			row := api.ReportRow{AccountID: r.ID, Code: r.Code, Name: r.Name, SystemKey: r.SystemKey.String}
			switch r.Type {
			case api.TypeAsset:
				row.Amount = net
				out.TotalAssets += net
				if net != 0 || r.ArchivedAt == nil {
					out.Assets = append(out.Assets, row)
				}
			case api.TypeLiability:
				row.Amount = -net
				out.TotalLiabilities += -net
				if net != 0 || r.ArchivedAt == nil {
					out.Liabilities = append(out.Liabilities, row)
				}
			case api.TypeEquity:
				row.Amount = -net
				out.TotalEquity += -net
				if net != 0 || r.ArchivedAt == nil {
					out.Equity = append(out.Equity, row)
				}
			default: // revenue, cogs, expense: earnings so far
				out.CurrentEarnings += -net
			}
		}
		out.TotalLiabEquity = out.TotalLiabilities + out.TotalEquity + out.CurrentEarnings
		out.Balanced = out.TotalAssets == out.TotalLiabEquity
		return nil
	})
	return out, err
}

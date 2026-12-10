package http

import (
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"pos/api/internal/http/gen"
	accounting "pos/api/internal/modules/accounting/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/httpx"
)

// accountingHandlers serves the module finance.accounting (docs/specs/modules/finance-accounting.md).
// Who may call is the route policy's; the service refuses everything while the module is off.
type accountingHandlers struct {
	svc accounting.Service
}

// apiWithAccounting puts the accounting handlers over the rest of the API (see apiWithAuth).
type apiWithAccounting struct {
	gen.ServerInterface
	*accountingHandlers
}

// accountingCaller returns the member. The books are business-wide, so a member limited to some
// outlets is refused (403 outlet_out_of_scope) rather than shown the whole business.
func accountingCaller(w http.ResponseWriter, r *http.Request) (auth.Principal, bool) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.Kind != auth.KindUser {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return p, false
	}
	if !p.Scope.All() {
		httpx.WriteProblem(w, r, auth.ErrOutletOutOfScope.WithDetail("Laporan keuangan mencakup seluruh usaha."))
		return p, false
	}
	return p, true
}

func accountingWrite(w http.ResponseWriter, r *http.Request, status int, v any, err error) {
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, status, v)
}

func accountingActor(p auth.Principal) accounting.Actor {
	return accounting.Actor{MembershipID: uuid.NullUUID{UUID: p.MembershipID, Valid: p.MembershipID != uuid.Nil}}
}

func uuidPtr(p *openapi_types.UUID) *uuid.UUID {
	if p == nil {
		return nil
	}
	id := uuid.UUID(*p)
	return &id
}

func toGenAccount(a accounting.Account) gen.AccountingAccount {
	out := gen.AccountingAccount{Id: a.ID, Code: a.Code, Name: a.Name, Type: gen.AccountingAccountType(a.Type), Archived: a.Archived}
	if a.SystemKey != "" {
		k := a.SystemKey
		out.SystemKey = &k
	}
	return out
}

func toGenEntry(e accounting.Entry) gen.AccountingEntry {
	out := gen.AccountingEntry{
		Id: e.ID, Date: openapi_types.Date{Time: e.Date}, OccurredAt: e.OccurredAt, SourceType: gen.AccountingSourceType(e.SourceType),
		SourceId: e.SourceID, Kind: gen.AccountingEntryKind(e.Kind), Memo: e.Memo, Total: e.Total,
		Lines: make([]gen.AccountingEntryLine, 0, len(e.Lines)),
	}
	if e.OutletID.Valid {
		id := openapi_types.UUID(e.OutletID.UUID)
		out.OutletId = &id
	}
	if e.ReversesID.Valid {
		id := openapi_types.UUID(e.ReversesID.UUID)
		out.ReversesEntryId = &id
	}
	for _, l := range e.Lines {
		out.Lines = append(out.Lines, gen.AccountingEntryLine{LineNo: l.LineNo, AccountId: l.AccountID, AccountCode: l.AccountCode,
			AccountName: l.AccountName, Debit: l.Debit, Credit: l.Credit, Memo: l.Memo})
	}
	return out
}

func toGenRows(rows []accounting.ReportRow) []gen.AccountingReportRow {
	out := make([]gen.AccountingReportRow, 0, len(rows))
	for _, r := range rows {
		x := gen.AccountingReportRow{AccountId: r.AccountID, Code: r.Code, Name: r.Name, Amount: r.Amount}
		if r.SystemKey != "" {
			k := r.SystemKey
			x.SystemKey = &k
		}
		out = append(out, x)
	}
	return out
}

// genLedgerLine names the anonymous line type of gen.AccountingLedger.
type genLedgerLine = struct {
	Balance    gen.SignedMoney               `json:"balance"`
	Credit     gen.Money                     `json:"credit"`
	Date       openapi_types.Date            `json:"date"`
	Debit      gen.Money                     `json:"debit"`
	EntryId    openapi_types.UUID            `json:"entry_id"`
	Kind       gen.AccountingLedgerLinesKind `json:"kind"`
	Memo       string                        `json:"memo"`
	SourceType gen.AccountingSourceType      `json:"source_type"`
}

func date(t time.Time) openapi_types.Date { return openapi_types.Date{Time: t} }

func (a apiWithAccounting) GetAccountingSettings(w http.ResponseWriter, r *http.Request, _ gen.GetAccountingSettingsParams) {
	p, ok := accountingCaller(w, r)
	if !ok {
		return
	}
	s, err := a.svc.Settings(r.Context(), p.BusinessID)
	accountingWrite(w, r, http.StatusOK, gen.AccountingSettings{
		StartAt: s.StartAt, BackfilledAt: s.BackfilledAt, Timezone: s.Timezone, AccountCount: s.AccountCount,
	}, err)
}

func (a apiWithAccounting) GetAccountingAccounts(w http.ResponseWriter, r *http.Request, q gen.GetAccountingAccountsParams) {
	p, ok := accountingCaller(w, r)
	if !ok {
		return
	}
	items, err := a.svc.Accounts(r.Context(), p.BusinessID, q.IncludeArchived != nil && *q.IncludeArchived)
	out := make([]gen.AccountingAccount, 0, len(items))
	for _, i := range items {
		out = append(out, toGenAccount(i))
	}
	accountingWrite(w, r, http.StatusOK, map[string]any{"items": out}, err)
}

func (a apiWithAccounting) PostAccountingAccounts(w http.ResponseWriter, r *http.Request, _ gen.PostAccountingAccountsParams) {
	p, ok := accountingCaller(w, r)
	if !ok {
		return
	}
	var in gen.PostAccountingAccountsJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	acc, err := a.svc.CreateAccount(r.Context(), p.BusinessID, accounting.NewAccount{ID: in.Id, Code: in.Code, Name: in.Name, Type: string(in.Type)})
	accountingWrite(w, r, http.StatusCreated, toGenAccount(acc), err)
}

func (a apiWithAccounting) PatchAccountingAccountsAccountId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PatchAccountingAccountsAccountIdParams) {
	p, ok := accountingCaller(w, r)
	if !ok {
		return
	}
	var in gen.PatchAccountingAccountsAccountIdJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	acc, err := a.svc.UpdateAccount(r.Context(), p.BusinessID, id, accounting.AccountPatch{Code: in.Code, Name: in.Name, Archived: in.Archived})
	accountingWrite(w, r, http.StatusOK, toGenAccount(acc), err)
}

func (a apiWithAccounting) GetAccountingJournal(w http.ResponseWriter, r *http.Request, q gen.GetAccountingJournalParams) {
	p, ok := accountingCaller(w, r)
	if !ok {
		return
	}
	f := accounting.JournalFilter{From: q.From.Time, To: q.To.Time, OutletID: uuidPtr(q.OutletId), AccountID: uuidPtr(q.AccountId)}
	if q.SourceType != nil {
		f.SourceType = string(*q.SourceType)
	}
	if q.Limit != nil {
		f.Limit = *q.Limit
	}
	if q.Offset != nil {
		f.Offset = *q.Offset
	}
	page, err := a.svc.Journal(r.Context(), p.BusinessID, f)
	out := gen.AccountingJournalPage{Items: make([]gen.AccountingEntry, 0, len(page.Items)), Total: page.Total}
	for _, e := range page.Items {
		out.Items = append(out.Items, toGenEntry(e))
	}
	accountingWrite(w, r, http.StatusOK, out, err)
}

func (a apiWithAccounting) PostAccountingJournal(w http.ResponseWriter, r *http.Request, _ gen.PostAccountingJournalParams) {
	p, ok := accountingCaller(w, r)
	if !ok {
		return
	}
	var in gen.PostAccountingJournalJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	m := accounting.ManualEntry{ID: in.Id, Date: in.Date.Time, Lines: make([]accounting.ManualLine, 0, len(in.Lines))}
	if in.Memo != nil {
		m.Memo = *in.Memo
	}
	for _, l := range in.Lines {
		ml := accounting.ManualLine{AccountID: l.AccountId}
		if l.Debit != nil {
			ml.Debit = *l.Debit
		}
		if l.Credit != nil {
			ml.Credit = *l.Credit
		}
		if l.Memo != nil {
			ml.Memo = *l.Memo
		}
		m.Lines = append(m.Lines, ml)
	}
	e, err := a.svc.CreateManual(r.Context(), p.BusinessID, accountingActor(p), m)
	accountingWrite(w, r, http.StatusCreated, toGenEntry(e), err)
}

func (a apiWithAccounting) PostAccountingJournalEntryIdReverse(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostAccountingJournalEntryIdReverseParams) {
	p, ok := accountingCaller(w, r)
	if !ok {
		return
	}
	e, err := a.svc.Reverse(r.Context(), p.BusinessID, accountingActor(p), id)
	accountingWrite(w, r, http.StatusCreated, toGenEntry(e), err)
}

func (a apiWithAccounting) GetAccountingLedger(w http.ResponseWriter, r *http.Request, q gen.GetAccountingLedgerParams) {
	p, ok := accountingCaller(w, r)
	if !ok {
		return
	}
	limit, offset := 100, 0
	if q.Limit != nil {
		limit = *q.Limit
	}
	if q.Offset != nil {
		offset = *q.Offset
	}
	l, err := a.svc.Ledger(r.Context(), p.BusinessID, q.AccountId, q.From.Time, q.To.Time, uuidPtr(q.OutletId), limit, offset)
	if err != nil {
		accountingWrite(w, r, http.StatusOK, nil, err)
		return
	}
	out := gen.AccountingLedger{Account: toGenAccount(l.Account), From: date(l.From), To: date(l.To), Opening: l.Opening,
		Debit: l.Debit, Credit: l.Credit, Closing: l.Closing, Total: l.Total}
	out.Lines = make([]genLedgerLine, 0, len(l.Lines))
	for _, x := range l.Lines {
		out.Lines = append(out.Lines, genLedgerLine{Balance: x.Balance, Credit: x.Credit, Date: date(x.Date), Debit: x.Debit, EntryId: x.EntryID,
			Kind: gen.AccountingLedgerLinesKind(x.Kind), Memo: x.Memo, SourceType: gen.AccountingSourceType(x.SourceType)})
	}
	accountingWrite(w, r, http.StatusOK, out, nil)
}

func (a apiWithAccounting) GetAccountingProfitLoss(w http.ResponseWriter, r *http.Request, q gen.GetAccountingProfitLossParams) {
	p, ok := accountingCaller(w, r)
	if !ok {
		return
	}
	pl, err := a.svc.ProfitLoss(r.Context(), p.BusinessID, q.From.Time, q.To.Time, uuidPtr(q.OutletId))
	accountingWrite(w, r, http.StatusOK, gen.AccountingProfitLoss{
		From: date(pl.From), To: date(pl.To), Revenue: toGenRows(pl.Revenue), TotalRevenue: pl.TotalRevenue, NetSales: pl.NetSales,
		Cogs: toGenRows(pl.COGS), TotalCogs: pl.TotalCOGS, GrossProfit: pl.GrossProfit, Expenses: toGenRows(pl.Expenses),
		TotalExpenses: pl.TotalExpenses, NetProfit: pl.NetProfit,
	}, err)
}

func (a apiWithAccounting) GetAccountingBalanceSheet(w http.ResponseWriter, r *http.Request, q gen.GetAccountingBalanceSheetParams) {
	p, ok := accountingCaller(w, r)
	if !ok {
		return
	}
	b, err := a.svc.BalanceSheet(r.Context(), p.BusinessID, q.AsOf.Time, uuidPtr(q.OutletId))
	accountingWrite(w, r, http.StatusOK, gen.AccountingBalanceSheet{
		AsOf: date(b.AsOf), Assets: toGenRows(b.Assets), TotalAssets: b.TotalAssets, Liabilities: toGenRows(b.Liabilities),
		TotalLiabilities: b.TotalLiabilities, Equity: toGenRows(b.Equity), TotalEquity: b.TotalEquity,
		CurrentEarnings: b.CurrentEarnings, TotalLiabilitiesEquity: b.TotalLiabEquity, Balanced: b.Balanced,
	}, err)
}

func (a apiWithAccounting) PostAccountingBackfill(w http.ResponseWriter, r *http.Request, _ gen.PostAccountingBackfillParams) {
	p, ok := accountingCaller(w, r)
	if !ok {
		return
	}
	res, err := a.svc.Backfill(r.Context(), p.BusinessID)
	accountingWrite(w, r, http.StatusOK, gen.AccountingBackfill{Posted: res.Posted, More: res.More, Since: res.Since}, err)
}

func (a apiWithAccounting) GetAccountingExport(w http.ResponseWriter, r *http.Request, q gen.GetAccountingExportParams) {
	p, ok := accountingCaller(w, r)
	if !ok {
		return
	}
	eq := accounting.ExportQuery{Report: string(q.Report), Format: string(deref(q.Format)), OutletID: uuidPtr(q.OutletId), AccountID: uuidPtr(q.AccountId)}
	if q.From != nil {
		eq.From = q.From.Time
	}
	if q.To != nil {
		eq.To = q.To.Time
	}
	if q.AsOf != nil {
		eq.AsOf = q.AsOf.Time
	}
	f, err := a.svc.Export(r.Context(), p.BusinessID, eq)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	w.Header().Set("Content-Type", f.ContentType)
	w.Header().Set("Content-Disposition", `attachment; filename="`+f.FileName+`"`)
	w.Header().Set("Content-Length", strconv.Itoa(len(f.Data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(f.Data)
}

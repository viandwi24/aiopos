package http

import (
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	payments "pos/api/internal/core/payments/api"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/httpx"
)

// paymentReconcileHandlers serves the provider routes, the settlement import and the reconciliation
// screens (PKG-03). Who may call is the route policy's; the settlement screens also need an account
// that covers every outlet, because a provider's settlement is not split by outlet.
type paymentReconcileHandlers struct {
	routing payments.Routing
	recon   payments.Reconciliation
}

type apiWithPaymentReconcile struct {
	gen.ServerInterface
	*paymentReconcileHandlers
}

func reconCaller(w http.ResponseWriter, r *http.Request) (auth.Principal, bool) {
	p, ok := memberPrincipal(w, r)
	if !ok {
		return p, false
	}
	if !p.Scope.All() {
		httpx.WriteProblem(w, r, auth.ErrOutletOutOfScope.WithDetail("Rekonsiliasi dan pencairan mencakup seluruh usaha."))
		return p, false
	}
	return p, true
}

func toGenRoute(r payments.Route) gen.PaymentRoute {
	return gen.PaymentRoute{MethodCode: r.MethodCode, MethodName: r.MethodName, MethodEnabled: r.MethodEnabled,
		Primary: strOrNil(r.Primary), Fallback: strOrNil(r.Fallback), FallbackOn: gen.PaymentRouteFallbackOn(r.FallbackOn),
		Effective: strOrNil(r.Effective)}
}

func (a apiWithPaymentReconcile) GetPaymentsRoutes(w http.ResponseWriter, r *http.Request, _ gen.GetPaymentsRoutesParams) {
	p, ok := memberPrincipal(w, r)
	if !ok {
		return
	}
	v, err := a.routing.Routes(r.Context(), p.BusinessID)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	out := gen.PaymentRoutes{DefaultProvider: strOrNil(v.DefaultProvider), Providers: []gen.PaymentProviderInfo{}, Routes: []gen.PaymentRoute{}}
	for _, pi := range v.Providers {
		out.Providers = append(out.Providers, gen.PaymentProviderInfo{Code: pi.Code, Qris: pi.QRIS, Cancel: pi.Cancel, Settlement: pi.Settlement, Default: pi.Default,
			AccountBound: &pi.AccountBound, AccountReady: &pi.AccountReady})
	}
	for _, rt := range v.Routes {
		out.Routes = append(out.Routes, toGenRoute(rt))
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, out)
}

func (a apiWithPaymentReconcile) PutPaymentsRoutesMethodCode(w http.ResponseWriter, r *http.Request, methodCode string, _ gen.PutPaymentsRoutesMethodCodeParams) {
	p, ok := memberPrincipal(w, r)
	if !ok {
		return
	}
	var in gen.PaymentRouteSet
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	set := payments.RouteSet{Primary: deref(in.Primary), Fallback: deref(in.Fallback)}
	if in.FallbackOn != nil {
		set.FallbackOn = string(*in.FallbackOn)
	}
	rt, err := a.routing.SetRoute(r.Context(), p.BusinessID, methodCode, set, paymentsActor(p))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, toGenRoute(rt))
}

func (a apiWithPaymentReconcile) GetPaymentsIntentsIntentIdAttempts(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.GetPaymentsIntentsIntentIdAttemptsParams) {
	p, ok := memberPrincipal(w, r)
	if !ok {
		return
	}
	list, err := a.routing.Attempts(r.Context(), p.BusinessID, id)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	items := make([]gen.PaymentIntentAttempt, 0, len(list))
	for _, x := range list {
		items = append(items, gen.PaymentIntentAttempt{Seq: x.Seq, ProviderCode: x.ProviderCode, Role: gen.PaymentIntentAttemptRole(x.Role),
			Outcome: gen.PaymentIntentAttemptOutcome(x.Outcome), Detail: strOrNil(x.Detail)})
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"items": items})
}

func importResult(res payments.ImportResult) gen.PaymentSettlementImportResult {
	c := res.Conflicts
	if c == nil {
		c = []string{}
	}
	return gen.PaymentSettlementImportResult{BatchId: res.BatchID, Inserted: res.Inserted, Duplicates: res.Duplicates, Conflicts: c}
}

func (a apiWithPaymentReconcile) PostPaymentsSettlementsImport(w http.ResponseWriter, r *http.Request, _ gen.PostPaymentsSettlementsImportParams) {
	p, ok := reconCaller(w, r)
	if !ok {
		return
	}
	var in gen.PaymentSettlementImport
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	res, err := a.recon.ImportCSV(r.Context(), p.BusinessID, payments.SettlementImport{ProviderCode: in.ProviderCode, Data: []byte(in.Csv)}, paymentsActor(p))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, importResult(res))
}

func (a apiWithPaymentReconcile) PostPaymentsSettlementsPull(w http.ResponseWriter, r *http.Request, _ gen.PostPaymentsSettlementsPullParams) {
	p, ok := reconCaller(w, r)
	if !ok {
		return
	}
	var in gen.PaymentSettlementPull
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	res, err := a.recon.Pull(r.Context(), p.BusinessID, payments.SettlementPull{ProviderCode: in.ProviderCode, From: in.From.Time, To: in.To.Time}, paymentsActor(p))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, importResult(res))
}

func (a apiWithPaymentReconcile) GetPaymentsSettlementsBatches(w http.ResponseWriter, r *http.Request, params gen.GetPaymentsSettlementsBatchesParams) {
	p, ok := reconCaller(w, r)
	if !ok {
		return
	}
	list, err := a.recon.Batches(r.Context(), p.BusinessID, deref(params.ProviderCode))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	items := make([]gen.PaymentSettlementBatch, 0, len(list))
	for _, b := range list {
		items = append(items, gen.PaymentSettlementBatch{Id: b.ID, ProviderCode: b.ProviderCode, Source: gen.PaymentSettlementBatchSource(b.Source),
			PeriodFrom: b.PeriodFrom, PeriodTo: b.PeriodTo, LineCount: b.LineCount, GrossTotal: b.GrossTotal, FeeTotal: b.FeeTotal,
			NetTotal: b.NetTotal, ImportedBy: b.ImportedBy, ImportedAt: b.ImportedAt})
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"items": items})
}

func dateOf(d *openapi_types.Date) *time.Time {
	if d == nil {
		return nil
	}
	t := d.Time
	return &t
}

func toGenRecon(x payments.ReconRow) gen.PaymentReconciliationRow {
	row := gen.PaymentReconciliationRow{
		ProviderCode: x.ProviderCode, ProviderRef: x.ProviderRef, Status: gen.PaymentReconciliationRowStatus(x.Status), EventAt: x.EventAt,
		PosAmount: x.POSAmount, ProviderGross: x.ProviderGross, ProviderFee: x.ProviderFee, ProviderNet: x.ProviderNet,
		IntentId: x.IntentID, OrderId: x.OrderID, OutletId: x.OutletID, PaymentId: x.PaymentID, NoteCount: x.NoteCount,
		LastNote: strOrNil(x.LastNote), LastNoteAt: x.LastNoteAt,
	}
	if x.SettlementDate != nil {
		row.SettlementDate = &openapi_types.Date{Time: *x.SettlementDate}
	}
	return row
}

type reconSummaryItem struct {
	Status string `json:"status"`
	Count  int64  `json:"count"`
	Amount int64  `json:"amount"`
}

func (a apiWithPaymentReconcile) GetPaymentsReconciliation(w http.ResponseWriter, r *http.Request, params gen.GetPaymentsReconciliationParams) {
	p, ok := reconCaller(w, r)
	if !ok {
		return
	}
	q := payments.ReconQuery{ProviderCode: deref(params.ProviderCode), From: dateOf(params.From), To: dateOf(params.To),
		Limit: deref(params.Limit), Offset: deref(params.Offset)}
	if params.Status != nil {
		q.Status = string(*params.Status)
	}
	page, err := a.recon.Reconcile(r.Context(), p.BusinessID, q)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	items := make([]gen.PaymentReconciliationRow, 0, len(page.Items))
	for _, x := range page.Items {
		items = append(items, toGenRecon(x))
	}
	sum := make([]reconSummaryItem, 0, len(page.Summary))
	for _, s := range page.Summary {
		sum = append(sum, reconSummaryItem{Status: s.Status, Count: s.Count, Amount: s.Amount})
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"items": items, "total": page.Total, "summary": sum})
}

func (a apiWithPaymentReconcile) GetPaymentsReconciliationExport(w http.ResponseWriter, r *http.Request, params gen.GetPaymentsReconciliationExportParams) {
	p, ok := reconCaller(w, r)
	if !ok {
		return
	}
	q := payments.ReconQuery{ProviderCode: deref(params.ProviderCode), From: dateOf(params.From), To: dateOf(params.To)}
	if params.Status != nil {
		q.Status = string(*params.Status)
	}
	report, format := "reconciliation", ""
	if params.Report != nil {
		report = string(*params.Report)
	}
	if params.Format != nil {
		format = string(*params.Format)
	}
	f, err := a.recon.Export(r.Context(), p.BusinessID, report, format, q)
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

func (a apiWithPaymentReconcile) PostPaymentsReconciliationNotes(w http.ResponseWriter, r *http.Request, _ gen.PostPaymentsReconciliationNotesParams) {
	p, ok := reconCaller(w, r)
	if !ok {
		return
	}
	var in gen.PaymentReconciliationNoteCreate
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	n, err := a.recon.AddNote(r.Context(), p.BusinessID, payments.NoteInput{
		ID: derefUUID(in.Id), ProviderCode: in.ProviderCode, ProviderRef: in.ProviderRef, Note: in.Note,
		IntentID: uuidPtr(in.IntentId), PaymentID: uuidPtr(in.PaymentId), OrderID: uuidPtr(in.OrderId),
	}, paymentsActor(p))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusCreated, gen.PaymentReconciliationNote{Id: n.ID, ProviderCode: n.ProviderCode, ProviderRef: n.ProviderRef,
		Status: gen.PaymentReconciliationNoteStatus(n.Status), Note: n.Note, CreatedBy: n.CreatedBy, CreatedAt: n.CreatedAt})
}

func derefUUID(p *openapi_types.UUID) uuid.UUID {
	if p == nil {
		return uuid.Nil
	}
	return *p
}

type settlementDayItem struct {
	ProviderCode   string `json:"provider_code"`
	SettlementDate string `json:"settlement_date"`
	Count          int64  `json:"count"`
	PosAmount      int64  `json:"pos_amount"`
	Gross          int64  `json:"gross"`
	Fee            int64  `json:"fee"`
	Net            int64  `json:"net"`
	Difference     int64  `json:"difference"`
	Matched        int64  `json:"matched"`
	AmountMismatch int64  `json:"amount_mismatch"`
	MissingInPos   int64  `json:"missing_in_pos"`
}

type settlementOpenItem struct {
	ProviderCode string `json:"provider_code"`
	Status       string `json:"status"`
	Count        int64  `json:"count"`
	Amount       int64  `json:"amount"`
}

func (a apiWithPaymentReconcile) GetPaymentsSettlementReport(w http.ResponseWriter, r *http.Request, params gen.GetPaymentsSettlementReportParams) {
	p, ok := reconCaller(w, r)
	if !ok {
		return
	}
	rep, err := a.recon.Report(r.Context(), p.BusinessID, deref(params.ProviderCode), dateOf(params.From), dateOf(params.To))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	days := make([]settlementDayItem, 0, len(rep.Days))
	for _, d := range rep.Days {
		days = append(days, settlementDayItem{ProviderCode: d.ProviderCode, SettlementDate: d.SettlementDate.Format(time.DateOnly), Count: d.Count,
			PosAmount: d.POSAmount, Gross: d.Gross, Fee: d.Fee, Net: d.Net, Difference: d.Difference, Matched: d.Matched,
			AmountMismatch: d.AmountMismatch, MissingInPos: d.MissingInPOS})
	}
	open := make([]settlementOpenItem, 0, len(rep.Open))
	for _, o := range rep.Open {
		open = append(open, settlementOpenItem{ProviderCode: o.ProviderCode, Status: o.Status, Count: o.Count, Amount: o.Amount})
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"days": days, "open": open})
}

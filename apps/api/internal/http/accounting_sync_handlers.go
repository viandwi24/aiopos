package http

import (
	"net/http"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"pos/api/internal/http/gen"
	accounting "pos/api/internal/modules/accounting/api"
	"pos/api/internal/platform/httpx"
)

// The external accounting connection (PAR-21, docs/specs/modules/finance-accounting.md "Sambungan eksternal").
// Same rules as the rest of the module: whole-business callers only, the service refuses while the module is off.
// The access key comes in on PUT /connection and never goes out: only its last four characters do.

func toGenSyncConnection(c accounting.SyncConnection) gen.AccountingSyncConnection {
	out := gen.AccountingSyncConnection{
		Provider: gen.AccountingSyncConnectionProvider(c.Provider), Label: c.Label, KeyHint: c.KeyHint,
		MockMode: gen.AccountingSyncConnectionMockMode(c.MockMode), PushFrom: date(c.PushFrom), LastTestAt: c.LastTestAt, LastTestOk: c.LastTestOK,
	}
	if c.LastTestError != "" {
		e := c.LastTestError
		out.LastTestError = &e
	}
	return out
}

func toGenSyncRun(r accounting.SyncRunResult) gen.AccountingSyncRun {
	return gen.AccountingSyncRun{Enqueued: r.Enqueued, Sent: r.Sent, Failed: r.Failed}
}

func toGenSyncMappings(items []accounting.SyncMapping) map[string]any {
	out := make([]gen.AccountingSyncMapping, 0, len(items))
	for _, m := range items {
		out = append(out, gen.AccountingSyncMapping{AccountId: m.AccountID, Code: m.Code, Name: m.Name, Type: gen.AccountingAccountType(m.Type), ExternalCode: m.ExternalCode})
	}
	return map[string]any{"items": out}
}

func (a apiWithAccounting) GetAccountingSync(w http.ResponseWriter, r *http.Request, _ gen.GetAccountingSyncParams) {
	p, ok := accountingCaller(w, r)
	if !ok {
		return
	}
	st, err := a.svc.SyncStatus(r.Context(), p.BusinessID)
	out := gen.AccountingSyncStatus{
		Provider: gen.AccountingSyncStatusProvider(st.Provider), Available: st.Available, Mock: st.Mock,
		Pending: st.Pending, Sending: st.Sending, Sent: st.Sent, Failed: st.Failed, UnmappedAccounts: st.Unmapped,
	}
	if st.Connection != nil {
		c := toGenSyncConnection(*st.Connection)
		out.Connection = &c
	}
	accountingWrite(w, r, http.StatusOK, out, err)
}

func (a apiWithAccounting) PutAccountingSyncConnection(w http.ResponseWriter, r *http.Request, _ gen.PutAccountingSyncConnectionParams) {
	p, ok := accountingCaller(w, r)
	if !ok {
		return
	}
	var in gen.PutAccountingSyncConnectionJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	req := accounting.SyncConnect{}
	if in.Key != nil {
		req.Key = *in.Key
	}
	if in.Label != nil {
		req.Label = *in.Label
	}
	c, err := a.svc.SyncConnect(r.Context(), p.BusinessID, accountingActor(p), req)
	accountingWrite(w, r, http.StatusOK, toGenSyncConnection(c), err)
}

func (a apiWithAccounting) DeleteAccountingSyncConnection(w http.ResponseWriter, r *http.Request, _ gen.DeleteAccountingSyncConnectionParams) {
	p, ok := accountingCaller(w, r)
	if !ok {
		return
	}
	if err := a.svc.SyncDisconnect(r.Context(), p.BusinessID); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	w.WriteHeader(http.StatusNoContent)
}

func (a apiWithAccounting) PostAccountingSyncConnectionTest(w http.ResponseWriter, r *http.Request, _ gen.PostAccountingSyncConnectionTestParams) {
	p, ok := accountingCaller(w, r)
	if !ok {
		return
	}
	c, err := a.svc.SyncTest(r.Context(), p.BusinessID)
	accountingWrite(w, r, http.StatusOK, toGenSyncConnection(c), err)
}

func (a apiWithAccounting) GetAccountingSyncMappings(w http.ResponseWriter, r *http.Request, _ gen.GetAccountingSyncMappingsParams) {
	p, ok := accountingCaller(w, r)
	if !ok {
		return
	}
	items, err := a.svc.SyncMappings(r.Context(), p.BusinessID)
	accountingWrite(w, r, http.StatusOK, toGenSyncMappings(items), err)
}

func (a apiWithAccounting) PutAccountingSyncMappings(w http.ResponseWriter, r *http.Request, _ gen.PutAccountingSyncMappingsParams) {
	p, ok := accountingCaller(w, r)
	if !ok {
		return
	}
	var in gen.PutAccountingSyncMappingsJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	puts := make([]accounting.SyncMappingPut, 0, len(in.Items))
	for _, it := range in.Items {
		puts = append(puts, accounting.SyncMappingPut{AccountID: it.AccountId, ExternalCode: it.ExternalCode})
	}
	items, err := a.svc.SyncSetMappings(r.Context(), p.BusinessID, puts)
	accountingWrite(w, r, http.StatusOK, toGenSyncMappings(items), err)
}

func (a apiWithAccounting) PostAccountingSyncSimulate(w http.ResponseWriter, r *http.Request, _ gen.PostAccountingSyncSimulateParams) {
	p, ok := accountingCaller(w, r)
	if !ok {
		return
	}
	var in gen.PostAccountingSyncSimulateJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	c, err := a.svc.SyncSimulate(r.Context(), p.BusinessID, string(in.Mode))
	accountingWrite(w, r, http.StatusOK, toGenSyncConnection(c), err)
}

func (a apiWithAccounting) PostAccountingSyncPush(w http.ResponseWriter, r *http.Request, _ gen.PostAccountingSyncPushParams) {
	p, ok := accountingCaller(w, r)
	if !ok {
		return
	}
	res, err := a.svc.SyncRun(r.Context(), p.BusinessID)
	accountingWrite(w, r, http.StatusOK, toGenSyncRun(res), err)
}

func (a apiWithAccounting) GetAccountingSyncPushes(w http.ResponseWriter, r *http.Request, q gen.GetAccountingSyncPushesParams) {
	p, ok := accountingCaller(w, r)
	if !ok {
		return
	}
	status, limit := "", 0
	if q.Status != nil {
		status = string(*q.Status)
	}
	if q.Limit != nil {
		limit = *q.Limit
	}
	rows, err := a.svc.SyncPushes(r.Context(), p.BusinessID, status, limit)
	items := make([]gen.AccountingSyncPush, 0, len(rows))
	for _, x := range rows {
		it := gen.AccountingSyncPush{
			Id: x.ID, EntryId: x.EntryID, Date: date(x.Date), SourceType: gen.AccountingSourceType(x.SourceType), Kind: gen.AccountingSyncPushKind(x.Kind),
			Memo: x.Memo, Total: x.Total, Status: gen.AccountingSyncPushStatus(x.Status), Attempts: x.Attempts, PushedAt: x.PushedAt,
		}
		if x.LastError != "" {
			e := x.LastError
			it.LastError = &e
		}
		if x.ExternalRef != "" {
			e := x.ExternalRef
			it.ExternalRef = &e
		}
		items = append(items, it)
	}
	accountingWrite(w, r, http.StatusOK, map[string]any{"items": items}, err)
}

func (a apiWithAccounting) PostAccountingSyncPushesRetry(w http.ResponseWriter, r *http.Request, _ gen.PostAccountingSyncPushesRetryParams) {
	p, ok := accountingCaller(w, r)
	if !ok {
		return
	}
	res, err := a.svc.SyncRetry(r.Context(), p.BusinessID, nil)
	accountingWrite(w, r, http.StatusOK, toGenSyncRun(res), err)
}

func (a apiWithAccounting) PostAccountingSyncPushesPushIdRetry(w http.ResponseWriter, r *http.Request, pushID openapi_types.UUID, _ gen.PostAccountingSyncPushesPushIdRetryParams) {
	p, ok := accountingCaller(w, r)
	if !ok {
		return
	}
	id := uuid.UUID(pushID)
	res, err := a.svc.SyncRetry(r.Context(), p.BusinessID, &id)
	accountingWrite(w, r, http.StatusOK, toGenSyncRun(res), err)
}

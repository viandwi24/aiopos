package http

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	payments "pos/api/internal/core/payments/api"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/auth"
)

type fakeRecon struct {
	payments.Reconciliation
	imported payments.SettlementImport
}

func (f *fakeRecon) ImportCSV(_ context.Context, _ uuid.UUID, in payments.SettlementImport, _ payments.Actor) (payments.ImportResult, error) {
	f.imported = in
	return payments.ImportResult{Inserted: 2}, nil
}

func (f *fakeRecon) Reconcile(context.Context, uuid.UUID, payments.ReconQuery) (payments.ReconPage, error) {
	return payments.ReconPage{}, nil
}

func (f *fakeRecon) Export(context.Context, uuid.UUID, string, string, payments.ReconQuery) (payments.File, error) {
	return payments.File{Data: []byte("a,b\n"), ContentType: "text/csv; charset=utf-8", FileName: "rekonsiliasi.csv"}, nil
}

func reconRequest(method, body string, scope auth.OutletScope) *http.Request {
	r := httptest.NewRequest(method, "/v1/payments/reconciliation", strings.NewReader(body))
	return r.WithContext(auth.WithPrincipal(r.Context(), auth.Principal{Kind: auth.KindUser, BusinessID: uuid.New(), Scope: scope,
		MembershipID: uuid.New(), UserID: uuid.New()}))
}

// A provider's settlement is not split by outlet, so an account limited to some outlets may not read or
// import it; an account covering every outlet gets the documented shapes (empty lists, not null).
func TestReconciliationNeedsEveryOutlet(t *testing.T) {
	f := &fakeRecon{}
	a := apiWithPaymentReconcile{paymentReconcileHandlers: &paymentReconcileHandlers{recon: f}}
	limited := auth.ScopeOf([]uuid.UUID{uuid.New()})

	w := httptest.NewRecorder()
	a.GetPaymentsReconciliation(w, reconRequest("GET", "", limited), gen.GetPaymentsReconciliationParams{})
	if w.Code != http.StatusForbidden {
		t.Fatalf("limited scope list: %d %s", w.Code, w.Body)
	}
	w = httptest.NewRecorder()
	a.PostPaymentsSettlementsImport(w, reconRequest("POST", `{"provider_code":"mock","csv":"x"}`, limited), gen.PostPaymentsSettlementsImportParams{})
	if w.Code != http.StatusForbidden || f.imported.ProviderCode != "" {
		t.Fatalf("limited scope import: %d %s %+v", w.Code, w.Body, f.imported)
	}

	w = httptest.NewRecorder()
	a.GetPaymentsReconciliation(w, reconRequest("GET", "", auth.ScopeAll()), gen.GetPaymentsReconciliationParams{})
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"items":[]`) || !strings.Contains(w.Body.String(), `"summary":[]`) {
		t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	w = httptest.NewRecorder()
	a.PostPaymentsSettlementsImport(w, reconRequest("POST", `{"provider_code":"mock","csv":"x"}`, auth.ScopeAll()), gen.PostPaymentsSettlementsImportParams{})
	if w.Code != http.StatusOK || f.imported.ProviderCode != "mock" || string(f.imported.Data) != "x" || !strings.Contains(w.Body.String(), `"conflicts":[]`) {
		t.Fatalf("import: %d %s %+v", w.Code, w.Body, f.imported)
	}
	w = httptest.NewRecorder()
	a.GetPaymentsReconciliationExport(w, reconRequest("GET", "", auth.ScopeAll()), gen.GetPaymentsReconciliationExportParams{})
	if w.Code != http.StatusOK || w.Header().Get("Content-Disposition") != `attachment; filename="rekonsiliasi.csv"` || w.Body.String() != "a,b\n" {
		t.Fatalf("export: %d %v %q", w.Code, w.Header(), w.Body)
	}
}

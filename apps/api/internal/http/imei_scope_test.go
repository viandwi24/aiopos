package http

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"pos/api/internal/http/gen"
	imei "pos/api/internal/modules/imei/api"
	"pos/api/internal/platform/auth"
)

// scopeSvc records what reached the service; everything else is the nil embedded interface (never called).
type scopeSvc struct {
	imei.Service
	transferOutlets []uuid.UUID
	transfers       int
	imports         int
	gapOutlets      []uuid.UUID
}

func (s *scopeSvc) Transfer(_ context.Context, _ uuid.UUID, in imei.TransferInput, outlets []uuid.UUID, _ imei.Actor) (imei.TransferResult, error) {
	s.transfers++
	s.transferOutlets = outlets
	return imei.TransferResult{ID: in.ID}, nil
}

func (s *scopeSvc) Import(context.Context, uuid.UUID, imei.ImportRequest, imei.Actor) (imei.ImportResult, error) {
	s.imports++
	return imei.ImportResult{}, nil
}

func (s *scopeSvc) Gap(_ context.Context, _ uuid.UUID, _ bool, outlets []uuid.UUID) ([]imei.GapRow, error) {
	s.gapOutlets = outlets
	return nil, nil
}

func imeiReq(t *testing.T, scope auth.OutletScope, method string, body []byte, ctype string) *http.Request {
	t.Helper()
	r := httptest.NewRequest(method, "/v1/imei/x", bytes.NewReader(body))
	r.Header.Set("Content-Type", ctype)
	return r.WithContext(auth.WithPrincipal(r.Context(), auth.Principal{
		Kind: auth.KindUser, BusinessID: uuid.New(), MembershipID: uuid.New(), UserID: uuid.New(), Scope: scope,
	}))
}

func problemCode(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var o map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &o)
	c, _ := o["code"].(string)
	return c
}

func TestImeiRoutesRespectOutletScope(t *testing.T) {
	mine, other := uuid.New(), uuid.New()
	restricted := auth.ScopeOf([]uuid.UUID{mine})
	svc := &scopeSvc{}
	a := apiWithImei{imeiHandlers: &imeiHandlers{svc: svc}}

	transfer := func(scope auth.OutletScope, from, to uuid.UUID) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]any{"id": uuid.New(), "from_outlet_id": from, "to_outlet_id": to, "unit_ids": []uuid.UUID{uuid.New()}})
		w := httptest.NewRecorder()
		a.PostImeiTransfers(w, imeiReq(t, scope, "POST", body, "application/json"), gen.PostImeiTransfersParams{})
		return w
	}
	// Either end out of scope: 403 and the service is never reached.
	for _, c := range [][2]uuid.UUID{{mine, other}, {other, mine}, {other, other}} {
		if w := transfer(restricted, c[0], c[1]); w.Code != 403 || problemCode(t, w) != "outlet_out_of_scope" {
			t.Fatalf("transfer %v: %d %s", c, w.Code, w.Body)
		}
	}
	if svc.transfers != 0 {
		t.Fatal("the service ran for an out of scope transfer")
	}
	// Both in scope: the scoped list goes to the service (and on to the core transfer).
	second := uuid.New()
	two := auth.ScopeOf([]uuid.UUID{mine, second})
	if w := transfer(two, mine, second); w.Code != 200 || len(svc.transferOutlets) != 2 {
		t.Fatalf("in scope: %d %s %v", w.Code, w.Body, svc.transferOutlets)
	}
	// An owner (all outlets) passes nil.
	if w := transfer(auth.ScopeAll(), mine, other); w.Code != 200 || svc.transferOutlets != nil {
		t.Fatalf("owner: %d %v", w.Code, svc.transferOutlets)
	}

	// Import into an outlet out of scope.
	imp := func(outlet uuid.UUID) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		fw, _ := mw.CreateFormFile("file", "a.csv")
		_, _ = fw.Write([]byte("serial\n1\n"))
		_ = mw.WriteField("outlet_id", outlet.String())
		_ = mw.Close()
		w := httptest.NewRecorder()
		a.PostImeiImports(w, imeiReq(t, restricted, "POST", buf.Bytes(), mw.FormDataContentType()), gen.PostImeiImportsParams{})
		return w
	}
	if w := imp(other); w.Code != 403 || problemCode(t, w) != "outlet_out_of_scope" || svc.imports != 0 {
		t.Fatalf("import to another outlet: %d %s", w.Code, w.Body)
	}
	if w := imp(mine); w.Code != 200 || svc.imports != 1 {
		t.Fatalf("import to own outlet: %d %s", w.Code, w.Body)
	}

	// The gap is limited to the member's outlets.
	w := httptest.NewRecorder()
	a.GetImeiGap(w, imeiReq(t, restricted, "GET", nil, "application/json"), gen.GetImeiGapParams{})
	if w.Code != 200 || len(svc.gapOutlets) != 1 || svc.gapOutlets[0] != mine {
		t.Fatalf("gap: %d %v", w.Code, svc.gapOutlets)
	}
}

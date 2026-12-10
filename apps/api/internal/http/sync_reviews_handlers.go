package http

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	devices "pos/api/internal/core/devices/api"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/httpx"
)

// "Perlu ditinjau" (US-143) is served by the devices domain when it offers devices.ReviewService;
// otherwise the operations stay unimplemented.

func (a apiWithDevices) reviewSvc(w http.ResponseWriter, r *http.Request) (devices.ReviewService, bool) {
	rs, ok := a.svc.(devices.ReviewService)
	if !ok {
		httpx.WriteProblem(w, r, apperr.ErrNotImplemented)
		return nil, false
	}
	return rs, true
}

func (a apiWithDevices) GetSyncReviews(w http.ResponseWriter, r *http.Request, p gen.GetSyncReviewsParams) {
	rs, ok := a.reviewSvc(w, r)
	if !ok {
		return
	}
	q := devices.ReviewQuery{OutletID: p.OutletId, DeviceID: p.DeviceId, Cursor: p.Cursor}
	if p.Status != nil {
		q.Status = string(*p.Status)
	}
	if p.Result != nil {
		q.Result = string(*p.Result)
	}
	if p.Code != nil {
		q.Code = *p.Code
	}
	if p.Limit != nil {
		q.Limit = *p.Limit
	}
	if p.From != nil {
		t := p.From.Time
		q.From = &t
	}
	if p.To != nil {
		t := p.To.Time
		q.To = &t
	}
	if q.From != nil && q.To != nil && q.To.Before(*q.From) {
		httpx.WriteProblem(w, r, apperr.ErrBadRequest.WithDetail("to tidak boleh sebelum from."))
		return
	}
	page, err := rs.ListReviews(r.Context(), q)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	items := make([]gen.SyncReview, 0, len(page.Items))
	for _, v := range page.Items {
		items = append(items, reviewBody(v))
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"items": items, "next_cursor": page.NextCursor, "open_count": page.OpenCount})
}

func (a apiWithDevices) GetSyncReviewsMutationId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.GetSyncReviewsMutationIdParams) {
	rs, ok := a.reviewSvc(w, r)
	if !ok {
		return
	}
	v, err := rs.GetReview(r.Context(), uuid.UUID(id))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	httpx.WriteJSON(w, r, http.StatusOK, reviewBody(v))
}

func (a apiWithDevices) PostSyncReviewsMutationIdResolve(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostSyncReviewsMutationIdResolveParams) {
	rs, ok := a.reviewSvc(w, r)
	if !ok {
		return
	}
	// The body is optional: no note is fine.
	var in gen.PostSyncReviewsMutationIdResolveJSONBody
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil && !errors.Is(err, io.EOF) {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			httpx.WriteProblem(w, r, err)
			return
		}
		httpx.WriteProblem(w, r, apperr.ErrBadRequest.WithDetail("Isi permintaan harus berupa JSON yang valid."))
		return
	}
	v, err := rs.ResolveReview(r.Context(), uuid.UUID(id), deref(in.Note))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	httpx.WriteJSON(w, r, http.StatusOK, reviewBody(v))
}

func reviewBody(v devices.Review) gen.SyncReview {
	out := gen.SyncReview{
		MutationId: v.MutationID, Type: v.Type, Result: gen.SyncReviewResult(v.Result), Code: v.Code, Held: v.Held,
		DeviceId: v.DeviceID, DeviceCode: v.DeviceCode, DeviceName: v.DeviceName, OutletId: v.OutletID,
		DeviceSeq: v.DeviceSeq, ReceivedAt: v.ReceivedAt, ActorName: v.ActorName, Status: gen.SyncReviewStatus(v.Status),
		ResolvedAt: v.ResolvedAt, ResolvedBy: v.ResolvedBy, ResolverName: v.ResolverName, Note: v.Note,
	}
	if s := v.Summary; s != nil {
		g := &gen.SyncReviewSummary{
			CreatedAt: s.CreatedAt, OrderId: s.OrderID, ShiftId: s.ShiftID, RefundId: s.RefundID, CustomerId: s.CustomerID,
			VariantId: s.VariantID, EntityId: s.EntityID, Total: s.Total, Paid: s.Paid, Lines: s.Lines, Payments: s.Payments,
		}
		if s.ActorID != uuid.Nil {
			id := s.ActorID
			g.ActorId = &id
		}
		if s.OrderNumber != "" {
			g.OrderNumber = &s.OrderNumber
		}
		if len(s.Methods) > 0 {
			g.Methods = &s.Methods
		}
		if s.Reason != "" {
			g.Reason = &s.Reason
		}
		if s.QtyDelta != "" {
			g.QtyDelta = &s.QtyDelta
		}
		if s.CreatedAt != nil {
			t := s.CreatedAt.UTC().Truncate(time.Millisecond)
			g.CreatedAt = &t
		}
		out.Summary = g
	}
	return out
}

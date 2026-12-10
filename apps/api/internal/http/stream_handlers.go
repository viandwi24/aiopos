package http

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	sales "pos/api/internal/core/sales/api"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/httpx"
	"pos/api/internal/platform/stream"
)

// Live stream and open-bill holds for devices (US-144, CORE-14 rule 5). The stream carries only
// signals; devices read data through pull (offline-sync.md section 4).

// Stream timings. A stream is closed after streamMaxAge (with jitter) so that a revoked device, whose
// token is checked only when it connects, loses it soon, and so connections spread over instances.
var (
	streamPing   = 25 * time.Second
	streamMaxAge = 5 * time.Minute
)

// errStreamBusy: this instance holds stream.MaxStreams streams, or is shutting down. The device
// keeps pulling on its timer and retries the stream later.
var errStreamBusy = apperr.New(apperr.KindUnavailable, "stream_busy", "Terlalu banyak stream terbuka, coba lagi nanti").WithRetryAfter(30)

type streamHandlers struct {
	hub *stream.Hub
}

type apiWithStream struct {
	gen.ServerInterface
	*streamHandlers
}

func (a apiWithStream) GetStream(w http.ResponseWriter, r *http.Request) { a.serve(w, r) }

func writeEvent(w http.ResponseWriter, rc *http.ResponseController, typ string, data any) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_ = rc.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", typ, b); err != nil {
		return err
	}
	return rc.Flush()
}

func (h *streamHandlers) serve(w http.ResponseWriter, r *http.Request) {
	d, ok := device(w, r)
	if !ok {
		return
	}
	sub, err := h.hub.SubscribeRole(d.BusinessID, d.OutletID, d.ID, d.Role)
	if err != nil {
		httpx.WriteProblem(w, r, errStreamBusy)
		return
	}
	defer sub.Close()

	rc := http.NewResponseController(w)
	hd := w.Header()
	hd.Set("Content-Type", "text/event-stream")
	hd.Set("Cache-Control", "no-store")
	hd.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	if _, err := fmt.Fprint(w, "retry: 3000\n\n"); err != nil {
		return
	}
	if err := writeEvent(w, rc, "ready", map[string]any{"server_time": time.Now().UTC()}); err != nil {
		return
	}

	ping := time.NewTicker(streamPing)
	defer ping.Stop()
	maxAge := streamMaxAge + time.Duration(rand.Int64N(int64(streamMaxAge/5)+1))
	end := time.NewTimer(maxAge)
	defer end.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-end.C:
			_ = writeEvent(w, rc, "bye", map[string]string{"reason": stream.ByeReconnect})
			return
		case <-sub.Done(): // replaced by a newer stream of this device, or the server is stopping
			_ = writeEvent(w, rc, "bye", map[string]string{"reason": sub.Reason()})
			return
		case <-ping.C:
			_ = rc.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil || rc.Flush() != nil {
				return
			}
		case ev := <-sub.Events():
			if sub.Lost() && ev.Type != stream.TypeChange {
				if err := writeEvent(w, rc, stream.TypeChange, map[string]string{"entity": "*"}); err != nil {
					return
				}
			}
			data := ev.Data
			if len(data) == 0 {
				data = json.RawMessage("{}")
			}
			if err := writeEvent(w, rc, ev.Type, data); err != nil {
				return
			}
		}
	}
}

// openOrdersHandlers serves the holds of open bills.
type openOrdersHandlers struct{ svc sales.OpenOrders }

type apiWithOpenOrders struct {
	gen.ServerInterface
	*openOrdersHandlers
}

func (a apiWithOpenOrders) PostOpenOrdersOrderIdClaim(w http.ResponseWriter, r *http.Request, orderID openapi_types.UUID) {
	d, ok := device(w, r)
	if !ok {
		return
	}
	c, err := a.svc.Claim(r.Context(), d, orderID)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{
		"order_id": c.OrderID, "granted": c.Granted, "device_id": c.DeviceID, "device_code": c.DeviceCode, "expires_at": c.ExpiresAt,
	})
}

func (a apiWithOpenOrders) DeleteOpenOrdersOrderIdClaim(w http.ResponseWriter, r *http.Request, orderID openapi_types.UUID) {
	d, ok := device(w, r)
	if !ok {
		return
	}
	if err := a.svc.Release(r.Context(), d, orderID); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

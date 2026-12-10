package http

import (
	"net/http"
	"time"

	devices "pos/api/internal/core/devices/api"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/httpx"
)

// rolesHandlers serves the device roles (PKG-02): the customer display feed and the queue board. Thin: decode, call
// core/devices, encode. Who may call them is in routepolicy.go (DeviceRoles).
type rolesHandlers struct{ svc devices.Roles }

type apiWithRoles struct {
	gen.ServerInterface
	*rolesHandlers
}

func (a apiWithRoles) PutDisplayState(w http.ResponseWriter, r *http.Request)  { a.publish(w, r) }
func (a apiWithRoles) PostDisplayHello(w http.ResponseWriter, r *http.Request) { a.hello(w, r) }
func (a apiWithRoles) GetQueue(w http.ResponseWriter, r *http.Request)         { a.queue(w, r) }

func (h *rolesHandlers) publish(w http.ResponseWriter, r *http.Request) {
	var in gen.DisplayState
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	st := devices.DisplayState{Phase: string(in.Phase), QRIS: in.Qris, Lines: []devices.DisplayLine{}}
	if in.Lines != nil {
		for _, l := range *in.Lines {
			st.Lines = append(st.Lines, devices.DisplayLine{Name: l.Name, Qty: l.Qty, Total: int64(l.Total)})
		}
	}
	if in.More != nil {
		st.More = *in.More
	}
	for dst, src := range map[*int64]*gen.Money{&st.Subtotal: in.Subtotal, &st.Discount: in.Discount, &st.Total: in.Total, &st.Change: in.Change} {
		if src != nil {
			*dst = int64(*src)
		}
	}
	if in.Extra != nil {
		st.Extra = *in.Extra
	}
	displays, err := h.svc.PublishDisplay(r.Context(), st)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, gen.DisplayPublished{Displays: displays})
}

func (h *rolesHandlers) hello(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.DisplayHello(r.Context()); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func queueEntries(in []devices.QueueEntry) []gen.QueueEntry {
	out := make([]gen.QueueEntry, 0, len(in))
	for _, e := range in {
		out = append(out, gen.QueueEntry{Number: e.Number, Since: e.Since})
	}
	return out
}

func (h *rolesHandlers) queue(w http.ResponseWriter, r *http.Request) {
	b, err := h.svc.QueueBoard(r.Context())
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, gen.QueueBoard{
		Preparing: queueEntries(b.Preparing), Ready: queueEntries(b.Ready), ServerTime: b.ServerTime.Truncate(time.Second)})
}

// nilIfEmpty is the pointer of a text, nil when it is empty (a field that only some answers carry).
func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

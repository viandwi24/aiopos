package http

import (
	"net/http"

	payments "pos/api/internal/core/payments/api"
	reports "pos/api/internal/core/reports/api"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/httpx"
)

// apiWithMdrConfig serves the owner's MDR table (PAR-23). Reading is report.view and adding is settings.manage:
// the route policy's; the rest (method kind, ranges, append-only) is the service's.
type apiWithMdrConfig struct {
	gen.ServerInterface
	svc payments.Mdr
}

// apiWithMdrReport serves GET /v1/reports/mdr.
type apiWithMdrReport struct {
	gen.ServerInterface
	svc reports.Mdr
}

func mdrRateView(m payments.MdrRate) gen.MdrRate {
	from, _ := parseDate(m.EffectiveFrom)
	return gen.MdrRate{
		Id: m.ID, MethodCode: m.MethodCode, MethodName: m.MethodName, PctBp: int(m.PctBP), FixedAmount: m.FixedAmount,
		EffectiveFrom: from, Note: m.Note, CreatedAt: m.CreatedAt,
	}
}

func (a apiWithMdrConfig) GetPaymentMdr(w http.ResponseWriter, r *http.Request, _ gen.GetPaymentMdrParams) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.Kind != auth.KindUser {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return
	}
	list, err := a.svc.ListMdr(r.Context(), p.BusinessID)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	items := make([]gen.MdrRate, 0, len(list))
	for _, m := range list {
		items = append(items, mdrRateView(m))
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"items": items})
}

func (a apiWithMdrConfig) PostPaymentMdr(w http.ResponseWriter, r *http.Request, _ gen.PostPaymentMdrParams) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.Kind != auth.KindUser {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return
	}
	var in gen.MdrRateInput
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	m, err := a.svc.AddMdr(r.Context(), p.BusinessID, payments.MdrInput{
		ID: derefUUID(in.Id), MethodCode: in.MethodCode, PctBP: int32(in.PctBp), FixedAmount: in.FixedAmount,
		EffectiveFrom: dayOf(in.EffectiveFrom), Note: deref(in.Note),
	}, paymentsActor(p))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusCreated, mdrRateView(m))
}

func (a apiWithMdrReport) GetReportsMdr(w http.ResponseWriter, r *http.Request, q gen.GetReportsMdrParams) {
	pr, outlets, ok := reportCaller(w, r, q.OutletId, "Laporan MDR")
	if !ok {
		return
	}
	rep, err := a.svc.MdrReport(r.Context(), pr.BusinessID, salesQuery(pr, q.From, q.To, outlets))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	conv := func(m reports.MdrRow) gen.MdrRow {
		row := gen.MdrRow{
			MethodCode: m.MethodCode, MethodName: m.MethodName, PaymentCount: int(m.PaymentCount), Gross: m.Gross,
			Mdr: m.Mdr, Net: m.Net, UnratedAmount: m.UnratedAmount,
		}
		if m.Date != "" {
			if d, err := parseDate(m.Date); err == nil {
				row.Date = &d
			}
		}
		return row
	}
	out := gen.MdrReport{Days: make([]gen.MdrRow, 0, len(rep.Days)), Methods: make([]gen.MdrRow, 0, len(rep.Methods)), Totals: conv(rep.Totals)}
	out.From, out.To, out.Timezone, out.DevicesNotSynced = header(rep.Header)
	for _, d := range rep.Days {
		out.Days = append(out.Days, conv(d))
	}
	for _, m := range rep.Methods {
		out.Methods = append(out.Methods, conv(m))
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, out)
}

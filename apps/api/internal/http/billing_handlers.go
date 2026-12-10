package http

import (
	"io"
	"net/http"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	billing "pos/api/internal/core/billing/api"
	platform "pos/api/internal/core/platform/api"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/httpx"
)

// billingHandlers serves the Langganan screen and the billing provider webhook
// (docs/specs/billing.md). Who may call is the route policy's (billing.manage, owner only).
type billingHandlers struct {
	svc            billing.Service
	webhookLimit   *windowLimiter
	proxyHops      int
	clientIPHeader string
}

type apiWithBilling struct {
	gen.ServerInterface
	*billingHandlers
}

func (h *billingHandlers) member(w http.ResponseWriter, r *http.Request) (uuid.UUID, platform.Actor, bool) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.Kind != auth.KindUser {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return uuid.Nil, platform.Actor{}, false
	}
	return p.BusinessID, platform.Actor{
		MembershipID: uuid.NullUUID{UUID: p.MembershipID, Valid: true},
		UserID:       uuid.NullUUID{UUID: p.UserID, Valid: true},
	}, true
}

func (h *billingHandlers) reply(w http.ResponseWriter, r *http.Request, status int, body any, err error) {
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, status, body)
}

func (a apiWithBilling) GetBilling(w http.ResponseWriter, r *http.Request, _ gen.GetBillingParams) {
	biz, _, ok := a.member(w, r)
	if !ok {
		return
	}
	o, err := a.svc.Overview(r.Context(), biz)
	a.reply(w, r, http.StatusOK, overviewView(o), err)
}

func (a apiWithBilling) PostBillingPlanTrial(w http.ResponseWriter, r *http.Request, _ gen.PostBillingPlanTrialParams) {
	biz, by, ok := a.member(w, r)
	if !ok {
		return
	}
	o, err := a.svc.StartPlanTrial(r.Context(), biz, by)
	a.reply(w, r, http.StatusOK, overviewView(o), err)
}

func (a apiWithBilling) PostBillingPlanCheckout(w http.ResponseWriter, r *http.Request, _ gen.PostBillingPlanCheckoutParams) {
	biz, by, ok := a.member(w, r)
	if !ok {
		return
	}
	inv, created, err := a.svc.CheckoutPlan(r.Context(), biz, by)
	a.reply(w, r, createdStatus(created), invoiceView(inv), err)
}

func (a apiWithBilling) PostBillingModulesModuleKeyCheckout(w http.ResponseWriter, r *http.Request, key string, _ gen.PostBillingModulesModuleKeyCheckoutParams) {
	biz, by, ok := a.member(w, r)
	if !ok {
		return
	}
	inv, created, err := a.svc.CheckoutModule(r.Context(), biz, key, by)
	a.reply(w, r, createdStatus(created), invoiceView(inv), err)
}

func (a apiWithBilling) GetBillingInvoices(w http.ResponseWriter, r *http.Request, _ gen.GetBillingInvoicesParams) {
	biz, _, ok := a.member(w, r)
	if !ok {
		return
	}
	list, err := a.svc.ListInvoices(r.Context(), biz)
	a.reply(w, r, http.StatusOK, map[string]any{"items": invoicesView(list)}, err)
}

func (a apiWithBilling) GetBillingInvoicesInvoiceId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.GetBillingInvoicesInvoiceIdParams) {
	biz, _, ok := a.member(w, r)
	if !ok {
		return
	}
	inv, err := a.svc.GetInvoice(r.Context(), biz, id)
	a.reply(w, r, http.StatusOK, invoiceView(inv), err)
}

func (a apiWithBilling) PostBillingInvoicesInvoiceIdVoid(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostBillingInvoicesInvoiceIdVoidParams) {
	biz, by, ok := a.member(w, r)
	if !ok {
		return
	}
	inv, err := a.svc.VoidInvoice(r.Context(), biz, id, by)
	a.reply(w, r, http.StatusOK, invoiceView(inv), err)
}

func (a apiWithBilling) PostBillingMockSimulate(w http.ResponseWriter, r *http.Request, _ gen.PostBillingMockSimulateParams) {
	biz, _, ok := a.member(w, r)
	if !ok {
		return
	}
	var in gen.PostBillingMockSimulateJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	inv, err := a.svc.SimulatePay(r.Context(), biz, in.InvoiceId)
	a.reply(w, r, http.StatusOK, invoiceView(inv), err)
}

// PostWebhooksBillingProvider takes the raw body: the signature covers its exact bytes.
func (a apiWithBilling) PostWebhooksBillingProvider(w http.ResponseWriter, r *http.Request, provider string) {
	if wait, ok := a.webhookLimit.allow(httpx.ClientIP(r, a.clientIPHeader, a.proxyHops)); !ok {
		httpx.WriteProblem(w, r, apperr.ErrTooManyRequests.WithRetryAfter(wait))
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxWebhookBytes+1))
	if err != nil {
		httpx.WriteProblem(w, r, apperr.ErrBadRequest)
		return
	}
	if len(body) > maxWebhookBytes {
		httpx.WriteProblem(w, r, apperr.New(apperr.KindPayloadTooLarge, "payload_too_large", "Notifikasi terlalu besar"))
		return
	}
	if err := a.svc.HandleWebhook(r.Context(), provider, r.Header, body); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"received": true})
}

func createdStatus(created bool) int {
	if created {
		return http.StatusCreated
	}
	return http.StatusOK
}

func invoiceView(i billing.Invoice) gen.BillingInvoice {
	return gen.BillingInvoice{
		Id: i.ID, Number: i.Number, Kind: gen.BillingInvoiceKind(i.Kind), Subject: i.Subject, SubjectName: i.SubjectName,
		Outlets: i.Outlets, UnitPrice: i.UnitPrice, Amount: i.Amount, Status: gen.BillingInvoiceStatus(i.Status),
		Provider: i.Provider, IssuedAt: i.IssuedAt, PaidAt: i.PaidAt, VoidedAt: i.VoidedAt,
	}
}

func invoicesView(list []billing.Invoice) []gen.BillingInvoice {
	out := make([]gen.BillingInvoice, 0, len(list))
	for _, i := range list {
		out = append(out, invoiceView(i))
	}
	return out
}

func overviewView(o billing.Overview) gen.BillingOverview {
	out := gen.BillingOverview{
		Plan: gen.BillingPlan{
			Key: gen.BillingPlanKey(o.Plan.Key), Name: o.Plan.Name, State: gen.BillingPlanState(o.Plan.State),
			TrialEndsAt: o.Plan.TrialEndsAt, TrialDaysLeft: o.Plan.TrialDaysLeft, PaidUntil: o.Plan.PaidUntil,
			OutletsBilled: o.Plan.OutletsBilled, PricePerOutlet: o.Plan.PricePerOutlet, TrialDays: o.Plan.TrialDays,
			CanTrial: o.Plan.CanTrial, CanCheckout: o.Plan.CanCheckout,
		},
		Limits: gen.BillingPlanLimits{
			MaxOutlets: o.Limits.MaxOutlets, MaxUsers: o.Limits.MaxUsers,
			MaxDevicesPerOutlet: o.Limits.MaxDevicesPerOutlet, ReportMonths: o.Limits.ReportMonths,
		},
		Usage:     gen.BillingUsage{Outlets: o.Usage.Outlets, Users: o.Usage.Users, MaxDevicesPerOutlet: o.Usage.MaxDevicesPerOutlet},
		Modules:   make([]gen.BillingModule, 0, len(o.Modules)),
		Notices:   make([]gen.BillingNotice, 0, len(o.Notices)),
		Invoices:  invoicesView(o.Invoices),
		Provider:  o.Provider,
		Simulator: o.Simulator,
		Enforced:  o.Enforced,
	}
	out.UnmatchedPayments = make([]gen.BillingUnmatchedPayment, 0, len(o.Unmatched))
	for _, u := range o.Unmatched {
		out.UnmatchedPayments = append(out.UnmatchedPayments, gen.BillingUnmatchedPayment{
			Id: u.ID, InvoiceId: u.InvoiceID, InvoiceNumber: u.InvoiceNumber, EventId: u.EventID, Amount: u.Amount,
			InvoiceAmount: u.InvoiceAmount, Reason: gen.BillingUnmatchedPaymentReason(u.Reason), PaidAt: u.PaidAt, ReceivedAt: u.ReceivedAt,
		})
	}
	for _, m := range o.Modules {
		out.Modules = append(out.Modules, gen.BillingModule{
			Key: m.Key, Name: m.Name, Status: gen.BillingModuleStatus(m.Status), TrialEndsAt: m.TrialEndsAt,
			TrialDaysLeft: m.TrialDaysLeft, PaidUntil: m.PaidUntil, Price: m.Price, TrialDays: m.TrialDays,
			Action: gen.BillingModuleAction(m.Action),
		})
	}
	if len(o.Bundles) > 0 {
		bundles := make([]gen.BillingBundle, 0, len(o.Bundles))
		for _, b := range o.Bundles {
			v := gen.BillingBundle{Months: b.Months, DiscountBp: b.DiscountBP}
			if b.Quote != nil {
				v.Quote = &gen.BillingBundleQuote{
					Outlets: b.Quote.Outlets, List: b.Quote.List, Discount: b.Quote.Discount, Total: b.Quote.Total, PerMonth: b.Quote.PerMonth,
				}
			}
			bundles = append(bundles, v)
		}
		out.Bundles = &bundles
	}
	for _, n := range o.Notices {
		out.Notices = append(out.Notices, gen.BillingNotice{
			Kind: gen.BillingNoticeKind(n.Kind), Subject: n.Subject, Name: n.Name, EndsAt: n.EndsAt, DaysLeft: n.DaysLeft,
		})
	}
	return out
}

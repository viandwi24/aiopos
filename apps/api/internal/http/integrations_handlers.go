package http

import (
	"net/http"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	integrations "pos/api/internal/core/integrations/api"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/httpx"
)

// integrationsService is what the server needs from the integrations domain: the owner's admin calls and the
// key check of the public API (docs/specs/public-api.md).
type integrationsService interface {
	integrations.Admin
	integrations.Authenticator
}

// integrationsHandlers serves Pengaturan > Integrasi. Who may call is decided by the route policy table
// (integration.manage, sensitive for whatever shows a secret); the business comes from the principal.
type integrationsHandlers struct {
	svc integrationsService
}

// apiWithIntegrations puts the integrations handlers over the rest of the API (see apiWithAuth).
type apiWithIntegrations struct {
	gen.ServerInterface
	*integrationsHandlers
}

func (a apiWithIntegrations) GetIntegrationsOptions(w http.ResponseWriter, r *http.Request, _ gen.GetIntegrationsOptionsParams) {
	a.options(w, r)
}
func (a apiWithIntegrations) GetIntegrationsApiKeys(w http.ResponseWriter, r *http.Request, _ gen.GetIntegrationsApiKeysParams) {
	a.listKeys(w, r)
}
func (a apiWithIntegrations) PostIntegrationsApiKeys(w http.ResponseWriter, r *http.Request, _ gen.PostIntegrationsApiKeysParams) {
	a.createKey(w, r)
}
func (a apiWithIntegrations) PostIntegrationsApiKeysKeyIdRevoke(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostIntegrationsApiKeysKeyIdRevokeParams) {
	a.revokeKey(w, r, id)
}
func (a apiWithIntegrations) GetIntegrationsWebhooks(w http.ResponseWriter, r *http.Request, _ gen.GetIntegrationsWebhooksParams) {
	a.listWebhooks(w, r)
}
func (a apiWithIntegrations) PostIntegrationsWebhooks(w http.ResponseWriter, r *http.Request, _ gen.PostIntegrationsWebhooksParams) {
	a.createWebhook(w, r)
}
func (a apiWithIntegrations) PatchIntegrationsWebhooksWebhookId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PatchIntegrationsWebhooksWebhookIdParams) {
	a.updateWebhook(w, r, id)
}
func (a apiWithIntegrations) PostIntegrationsWebhooksWebhookIdRotateSecret(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostIntegrationsWebhooksWebhookIdRotateSecretParams) {
	a.rotateSecret(w, r, id)
}
func (a apiWithIntegrations) PostIntegrationsWebhooksWebhookIdTest(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostIntegrationsWebhooksWebhookIdTestParams) {
	a.sendTest(w, r, id)
}
func (a apiWithIntegrations) GetIntegrationsWebhooksWebhookIdDeliveries(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, p gen.GetIntegrationsWebhooksWebhookIdDeliveriesParams) {
	a.listDeliveries(w, r, id, p)
}
func (a apiWithIntegrations) PostIntegrationsWebhookDeliveriesDeliveryIdResend(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostIntegrationsWebhookDeliveriesDeliveryIdResendParams) {
	a.resend(w, r, id)
}

// caller returns the signed-in member; the route policy already demanded integration.manage.
func (h *integrationsHandlers) caller(w http.ResponseWriter, r *http.Request) (auth.Principal, integrations.Actor, bool) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.Kind != auth.KindUser {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return p, integrations.Actor{}, false
	}
	return p, integrations.Actor{MembershipID: p.MembershipID, UserID: p.UserID}, true
}

func options(list []integrations.Option) []gen.IntegrationOption {
	out := make([]gen.IntegrationOption, 0, len(list))
	for _, o := range list {
		out = append(out, gen.IntegrationOption{Key: o.Key, Label: o.Label})
	}
	return out
}

func (h *integrationsHandlers) options(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := h.caller(w, r); !ok {
		return
	}
	httpx.WriteJSON(w, r, http.StatusOK, gen.IntegrationOptions{Scopes: options(integrations.Scopes), EventTypes: options(integrations.EventTypes)})
}

func toGenKey(k integrations.Key) gen.ApiKey {
	return gen.ApiKey{Id: k.ID, Name: k.Name, Prefix: k.Prefix, Scopes: k.Scopes, RateLimitPerMin: k.RateLimitPerMin,
		CreatedAt: k.CreatedAt, LastUsedAt: k.LastUsedAt, RevokedAt: k.RevokedAt}
}

func (h *integrationsHandlers) listKeys(w http.ResponseWriter, r *http.Request) {
	p, _, ok := h.caller(w, r)
	if !ok {
		return
	}
	keys, err := h.svc.ListKeys(r.Context(), p.BusinessID)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	items := make([]gen.ApiKey, 0, len(keys))
	for _, k := range keys {
		items = append(items, toGenKey(k))
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"items": items})
}

func (h *integrationsHandlers) createKey(w http.ResponseWriter, r *http.Request) {
	p, by, ok := h.caller(w, r)
	if !ok {
		return
	}
	var in gen.CreateApiKeyRequest
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	scopes := make([]string, 0, len(in.Scopes))
	for _, s := range in.Scopes {
		scopes = append(scopes, string(s))
	}
	k, err := h.svc.CreateKey(r.Context(), p.BusinessID, integrations.KeyInput{Name: in.Name, Scopes: scopes, RateLimitPerMin: deref(in.RateLimitPerMin)}, by)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w) // the key is shown once: the idempotency store must not keep it
	httpx.WriteJSON(w, r, http.StatusCreated, gen.ApiKeyCreated{Key: toGenKey(k.Key), Secret: k.Secret})
}

func (h *integrationsHandlers) revokeKey(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	p, by, ok := h.caller(w, r)
	if !ok {
		return
	}
	k, err := h.svc.RevokeKey(r.Context(), p.BusinessID, id, by)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, toGenKey(k))
}

func toGenWebhook(w integrations.Webhook) gen.WebhookEndpoint {
	out := gen.WebhookEndpoint{Id: w.ID, Url: w.URL, Description: w.Description, EventTypes: w.EventTypes, SecretHint: w.SecretHint,
		Status: gen.WebhookEndpointStatus(w.Status), ConsecutiveFailures: w.ConsecutiveFailures, CreatedAt: w.CreatedAt, UpdatedAt: w.UpdatedAt}
	if w.DisabledReason != "" {
		reason := gen.WebhookEndpointDisabledReason(w.DisabledReason)
		out.DisabledReason = &reason
	}
	return out
}

func (h *integrationsHandlers) listWebhooks(w http.ResponseWriter, r *http.Request) {
	p, _, ok := h.caller(w, r)
	if !ok {
		return
	}
	list, err := h.svc.ListWebhooks(r.Context(), p.BusinessID)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	items := make([]gen.WebhookEndpoint, 0, len(list))
	for _, e := range list {
		items = append(items, toGenWebhook(e))
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"items": items})
}

func (h *integrationsHandlers) createWebhook(w http.ResponseWriter, r *http.Request) {
	p, by, ok := h.caller(w, r)
	if !ok {
		return
	}
	var in gen.CreateWebhookRequest
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	nw, err := h.svc.CreateWebhook(r.Context(), p.BusinessID, integrations.WebhookInput{URL: in.Url, Description: deref(in.Description), EventTypes: in.EventTypes}, by)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusCreated, gen.WebhookEndpointCreated{Webhook: toGenWebhook(nw.Webhook), Secret: nw.Secret})
}

func (h *integrationsHandlers) updateWebhook(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	p, by, ok := h.caller(w, r)
	if !ok {
		return
	}
	var in gen.UpdateWebhookRequest
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	patch := integrations.WebhookPatch{URL: in.Url, Description: in.Description, EventTypes: in.EventTypes}
	if in.Status != nil {
		s := string(*in.Status)
		patch.Status = &s
	}
	e, err := h.svc.UpdateWebhook(r.Context(), p.BusinessID, id, patch, by)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, toGenWebhook(e))
}

func (h *integrationsHandlers) rotateSecret(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	p, by, ok := h.caller(w, r)
	if !ok {
		return
	}
	nw, err := h.svc.RotateSecret(r.Context(), p.BusinessID, id, by)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, gen.WebhookEndpointCreated{Webhook: toGenWebhook(nw.Webhook), Secret: nw.Secret})
}

func toGenDelivery(d integrations.Delivery) gen.WebhookDelivery {
	out := gen.WebhookDelivery{Id: d.ID, EndpointId: d.EndpointID, EventId: d.EventID, EventType: d.EventType,
		Status: gen.WebhookDeliveryStatus(d.Status), Attempts: d.Attempts, NextAttemptAt: d.NextAttemptAt,
		LastStatusCode: d.LastStatus, DeliveredAt: d.DeliveredAt, CreatedAt: d.CreatedAt,
		RecentAttempts: make([]gen.WebhookAttempt, 0, len(d.Recent))}
	if d.LastError != "" {
		e := d.LastError
		out.LastError = &e
	}
	for _, a := range d.Recent {
		at := gen.WebhookAttempt{AttemptNo: a.No, StartedAt: a.StartedAt, DurationMs: a.DurationMs, StatusCode: a.StatusCode}
		if a.ErrorCode != "" {
			e := a.ErrorCode
			at.ErrorCode = &e
		}
		out.RecentAttempts = append(out.RecentAttempts, at)
	}
	return out
}

func (h *integrationsHandlers) sendTest(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	p, by, ok := h.caller(w, r)
	if !ok {
		return
	}
	d, err := h.svc.SendTest(r.Context(), p.BusinessID, id, by)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, toGenDelivery(d))
}

func (h *integrationsHandlers) listDeliveries(w http.ResponseWriter, r *http.Request, id uuid.UUID, params gen.GetIntegrationsWebhooksWebhookIdDeliveriesParams) {
	p, _, ok := h.caller(w, r)
	if !ok {
		return
	}
	var after *uuid.UUID
	if c := deref(params.Cursor); c != "" {
		u, err := uuid.Parse(c)
		if err != nil {
			httpx.WriteProblem(w, r, integrations.ErrCursorBroken)
			return
		}
		after = &u
	}
	page, err := h.svc.ListDeliveries(r.Context(), p.BusinessID, id, after, deref(params.Limit))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	items := make([]gen.WebhookDelivery, 0, len(page.Items))
	for _, d := range page.Items {
		items = append(items, toGenDelivery(d))
	}
	var next *string
	if page.NextCursor != nil {
		s := page.NextCursor.String()
		next = &s
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, gen.WebhookDeliveryPage{Items: items, NextCursor: next})
}

func (h *integrationsHandlers) resend(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	p, by, ok := h.caller(w, r)
	if !ok {
		return
	}
	d, err := h.svc.ResendDelivery(r.Context(), p.BusinessID, id, by)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, toGenDelivery(d))
}

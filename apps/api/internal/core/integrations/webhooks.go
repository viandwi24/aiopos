package integrations

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/integrations/api"
	"pos/api/internal/core/integrations/store"
)

func webhookOf(w store.WebhookEndpoint) api.Webhook {
	return api.Webhook{ID: w.ID, URL: w.Url, Description: w.Description, EventTypes: w.EventTypes, SecretHint: w.SecretHint,
		Status: w.Status, DisabledReason: w.DisabledReason.String, ConsecutiveFailures: int(w.ConsecutiveFailures),
		CreatedAt: w.CreatedAt, UpdatedAt: w.UpdatedAt, DisabledAt: w.DisabledAt}
}

func cleanEvents(in []string) ([]string, error) {
	if len(in) == 0 {
		return nil, api.ErrValidation.WithDetail("Pilih minimal satu jenis kejadian.").WithField("event_types", "required", "Pilih minimal satu")
	}
	out := make([]string, 0, len(in))
	for _, t := range in {
		if !api.ValidEvent(t) {
			return nil, api.ErrEventUnknown.WithDetail("Jenis kejadian %q tidak dikenal.", t).WithField("event_types", "unknown", t)
		}
		if !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	slices.Sort(out)
	return out, nil
}

func cleanDescription(d string) (string, error) {
	d = strings.TrimSpace(d)
	if len([]rune(d)) > api.MaxDescriptionLen {
		return "", api.ErrValidation.WithDetail("Deskripsi paling banyak %d karakter.", api.MaxDescriptionLen).WithField("description", "max", "Terlalu panjang")
	}
	return d, nil
}

// ListWebhooks implements api.Admin.
func (s *Service) ListWebhooks(ctx context.Context, businessID uuid.UUID) ([]api.Webhook, error) {
	var out []api.Webhook
	err := s.tx(ctx, businessID, func(ctx context.Context, q *store.Queries) error {
		rows, err := q.ListWebhooks(ctx, businessID)
		if err != nil {
			return fmt.Errorf("list webhooks: %w", err)
		}
		out = make([]api.Webhook, 0, len(rows))
		for _, r := range rows {
			out = append(out, webhookOf(r))
		}
		return nil
	})
	return out, err
}

// CreateWebhook implements api.Admin. The secret is returned once.
func (s *Service) CreateWebhook(ctx context.Context, businessID uuid.UUID, in api.WebhookInput, by api.Actor) (api.NewWebhook, error) {
	if err := s.validateURL(in.URL); err != nil {
		return api.NewWebhook{}, err
	}
	events, err := cleanEvents(in.EventTypes)
	if err != nil {
		return api.NewWebhook{}, err
	}
	desc, err := cleanDescription(in.Description)
	if err != nil {
		return api.NewWebhook{}, err
	}
	id, err := newID()
	if err != nil {
		return api.NewWebhook{}, err
	}
	secret, err := newWebhookSecret()
	if err != nil {
		return api.NewWebhook{}, err
	}
	enc, err := s.seal(id, secret)
	if err != nil {
		return api.NewWebhook{}, err
	}
	var out api.NewWebhook
	err = s.tx(ctx, businessID, func(ctx context.Context, q *store.Queries) error {
		n, err := q.CountWebhooks(ctx, businessID)
		if err != nil {
			return fmt.Errorf("count webhooks: %w", err)
		}
		if n >= api.MaxWebhooks {
			return api.ErrLimitReached.WithDetail("Paling banyak %d endpoint webhook.", api.MaxWebhooks)
		}
		row, err := q.InsertWebhook(ctx, store.InsertWebhookParams{ID: id, BusinessID: businessID, Url: in.URL, Description: desc,
			EventTypes: events, SecretEnc: enc, SecretHint: secretHint(secret), CreatedBy: nullUUID(by.MembershipID)})
		if err != nil {
			return fmt.Errorf("insert webhook: %w", err)
		}
		out = api.NewWebhook{Webhook: webhookOf(row), Secret: secret}
		return audit(ctx, q, businessID, by, api.AuditWebhookCreated, api.TargetWebhook, id, map[string]any{"url": in.URL, "event_types": events})
	})
	return out, err
}

// UpdateWebhook implements api.Admin.
func (s *Service) UpdateWebhook(ctx context.Context, businessID, id uuid.UUID, p api.WebhookPatch, by api.Actor) (api.Webhook, error) {
	var upd store.UpdateWebhookParams
	upd.BusinessID, upd.ID = businessID, id
	changed := map[string]any{}
	if p.URL != nil {
		if err := s.validateURL(*p.URL); err != nil {
			return api.Webhook{}, err
		}
		upd.Url = pgtype.Text{String: *p.URL, Valid: true}
		changed["url"] = *p.URL
	}
	if p.Description != nil {
		d, err := cleanDescription(*p.Description)
		if err != nil {
			return api.Webhook{}, err
		}
		upd.Description = pgtype.Text{String: d, Valid: true}
		changed["description"] = d
	}
	if p.EventTypes != nil {
		ev, err := cleanEvents(*p.EventTypes)
		if err != nil {
			return api.Webhook{}, err
		}
		upd.EventTypes = ev
		changed["event_types"] = ev
	}
	if p.Status != nil && *p.Status != api.StatusActive && *p.Status != api.StatusDisabled {
		return api.Webhook{}, api.ErrValidation.WithDetail("Status harus active atau disabled.").WithField("status", "enum", "active atau disabled")
	}
	var out api.Webhook
	err := s.tx(ctx, businessID, func(ctx context.Context, q *store.Queries) error {
		if _, err := q.GetWebhook(ctx, store.GetWebhookParams{BusinessID: businessID, ID: id}); err != nil {
			return notFound(err, api.ErrWebhookNotFound)
		}
		row, err := q.UpdateWebhook(ctx, upd)
		if err != nil {
			return fmt.Errorf("update webhook: %w", err)
		}
		if p.Status != nil && *p.Status != row.Status {
			row, err = q.SetWebhookStatus(ctx, store.SetWebhookStatusParams{BusinessID: businessID, ID: id, Status: *p.Status, Reason: api.DisabledManual})
			if err != nil {
				return fmt.Errorf("set webhook status: %w", err)
			}
			changed["status"] = *p.Status
		}
		out = webhookOf(row)
		if len(changed) == 0 {
			return nil
		}
		return audit(ctx, q, businessID, by, api.AuditWebhookUpdated, api.TargetWebhook, id, changed)
	})
	return out, err
}

// RotateSecret implements api.Admin: the old secret stops working at once.
func (s *Service) RotateSecret(ctx context.Context, businessID, id uuid.UUID, by api.Actor) (api.NewWebhook, error) {
	secret, err := newWebhookSecret()
	if err != nil {
		return api.NewWebhook{}, err
	}
	enc, err := s.seal(id, secret)
	if err != nil {
		return api.NewWebhook{}, err
	}
	var out api.NewWebhook
	err = s.tx(ctx, businessID, func(ctx context.Context, q *store.Queries) error {
		row, err := q.RotateWebhookSecret(ctx, store.RotateWebhookSecretParams{BusinessID: businessID, ID: id, SecretEnc: enc, SecretHint: secretHint(secret)})
		if err != nil {
			return notFound(err, api.ErrWebhookNotFound)
		}
		out = api.NewWebhook{Webhook: webhookOf(row), Secret: secret}
		return audit(ctx, q, businessID, by, api.AuditWebhookRotated, api.TargetWebhook, id, map[string]any{})
	})
	return out, err
}

func deliveryOf(d store.WebhookDelivery) api.Delivery {
	return api.Delivery{ID: d.ID, EndpointID: d.EndpointID, EventID: d.EventID, EventType: d.EventType, Status: d.Status,
		Attempts: int(d.Attempts), NextAttemptAt: d.NextAttemptAt, LastStatus: intPtr(d.LastStatusCode), LastError: d.LastError.String,
		DeliveredAt: d.DeliveredAt, CreatedAt: d.CreatedAt}
}

const recentAttempts = 5

// withAttempts fills Recent of each delivery with its latest attempts.
func withAttempts(ctx context.Context, q *store.Queries, businessID uuid.UUID, items []api.Delivery) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(items))
	for i, d := range items {
		ids[i] = d.ID
	}
	rows, err := q.ListAttempts(ctx, store.ListAttemptsParams{BusinessID: businessID, DeliveryIds: ids})
	if err != nil {
		return fmt.Errorf("list attempts: %w", err)
	}
	byID := map[uuid.UUID][]api.Attempt{}
	for _, r := range rows {
		if len(byID[r.DeliveryID]) >= recentAttempts {
			continue
		}
		byID[r.DeliveryID] = append(byID[r.DeliveryID], api.Attempt{No: int(r.AttemptNo), StartedAt: r.StartedAt,
			DurationMs: int(r.DurationMs), StatusCode: intPtr(r.StatusCode), ErrorCode: r.ErrorCode.String})
	}
	for i := range items {
		items[i].Recent = byID[items[i].ID]
		if items[i].Recent == nil {
			items[i].Recent = []api.Attempt{}
		}
	}
	return nil
}

// ListDeliveries implements api.Admin: the log of one endpoint, newest first.
func (s *Service) ListDeliveries(ctx context.Context, businessID, webhookID uuid.UUID, after *uuid.UUID, limit int) (api.DeliveryPage, error) {
	if limit <= 0 {
		limit = api.DefaultPage
	}
	limit = min(limit, api.MaxPage)
	var page api.DeliveryPage
	err := s.tx(ctx, businessID, func(ctx context.Context, q *store.Queries) error {
		if _, err := q.GetWebhook(ctx, store.GetWebhookParams{BusinessID: businessID, ID: webhookID}); err != nil {
			return notFound(err, api.ErrWebhookNotFound)
		}
		var before uuid.NullUUID
		if after != nil {
			before = nullUUID(*after)
		}
		rows, err := q.ListDeliveries(ctx, store.ListDeliveriesParams{BusinessID: businessID, EndpointID: webhookID, BeforeID: before, RowLimit: int32(limit + 1)})
		if err != nil {
			return fmt.Errorf("list deliveries: %w", err)
		}
		if len(rows) > limit {
			rows = rows[:limit]
			last := rows[len(rows)-1].ID
			page.NextCursor = &last
		}
		page.Items = make([]api.Delivery, 0, len(rows))
		for _, r := range rows {
			page.Items = append(page.Items, deliveryOf(r))
		}
		return withAttempts(ctx, q, businessID, page.Items)
	})
	return page, err
}

// ResendDelivery implements api.Admin: back to pending, due now, attempts counted from zero.
func (s *Service) ResendDelivery(ctx context.Context, businessID, id uuid.UUID, by api.Actor) (api.Delivery, error) {
	var out api.Delivery
	err := s.tx(ctx, businessID, func(ctx context.Context, q *store.Queries) error {
		if _, err := q.GetDelivery(ctx, store.GetDeliveryParams{BusinessID: businessID, ID: id}); err != nil {
			return notFound(err, api.ErrDeliveryNotFound)
		}
		row, err := q.ResendDelivery(ctx, store.ResendDeliveryParams{BusinessID: businessID, ID: id, Now: s.now()})
		if err != nil {
			return notFound(err, api.ErrDeliveryPending)
		}
		out = deliveryOf(row)
		out.Recent = []api.Attempt{}
		return audit(ctx, q, businessID, by, api.AuditDeliveryResent, api.TargetDelivery, id, map[string]any{"event_type": row.EventType})
	})
	return out, err
}

// SendTest implements api.Admin: a ping event, sent now through the same path as every delivery.
func (s *Service) SendTest(ctx context.Context, businessID, id uuid.UUID, by api.Actor) (api.Delivery, error) {
	deliveryID, err := newID()
	if err != nil {
		return api.Delivery{}, err
	}
	eventID, err := newID()
	if err != nil {
		return api.Delivery{}, err
	}
	now := s.now()
	body, err := json.Marshal(envelope{ID: eventID, Type: api.EventPing, Version: 1, BusinessID: businessID, OccurredAt: now,
		Data: json.RawMessage(`{"message":"ping"}`)})
	if err != nil {
		return api.Delivery{}, fmt.Errorf("ping envelope: %w", err)
	}
	err = s.tx(ctx, businessID, func(ctx context.Context, q *store.Queries) error {
		if _, err := q.GetWebhook(ctx, store.GetWebhookParams{BusinessID: businessID, ID: id}); err != nil {
			return notFound(err, api.ErrWebhookNotFound)
		}
		if _, err := q.InsertDelivery(ctx, store.InsertDeliveryParams{ID: deliveryID, BusinessID: businessID, EndpointID: id,
			EventID: eventID, EventType: api.EventPing, Payload: body, NextAttemptAt: now}); err != nil {
			return fmt.Errorf("insert ping: %w", err)
		}
		// Leased at once so the job leaves it to this call.
		if err := q.SaveDeliveryResult(ctx, store.SaveDeliveryResultParams{BusinessID: businessID, ID: deliveryID, Status: api.DeliveryPending,
			NextAttemptAt: now.Add(leaseFor)}); err != nil {
			return fmt.Errorf("lease ping: %w", err)
		}
		return audit(ctx, q, businessID, by, api.AuditWebhookTestSent, api.TargetWebhook, id, map[string]any{})
	})
	if err != nil {
		return api.Delivery{}, err
	}
	if err := s.attempt(ctx, businessID, claim{ID: deliveryID, EndpointID: id, EventID: eventID, EventType: api.EventPing, Payload: body}); err != nil {
		return api.Delivery{}, err
	}
	var out api.Delivery
	err = s.tx(ctx, businessID, func(ctx context.Context, q *store.Queries) error {
		row, err := q.GetDelivery(ctx, store.GetDeliveryParams{BusinessID: businessID, ID: deliveryID})
		if err != nil {
			return fmt.Errorf("read ping: %w", err)
		}
		out = deliveryOf(row)
		items := []api.Delivery{out}
		if err := withAttempts(ctx, q, businessID, items); err != nil {
			return err
		}
		out = items[0]
		return nil
	})
	return out, err
}

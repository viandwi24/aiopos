package integrations

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/integrations/api"
	"pos/api/internal/core/integrations/store"
	"pos/api/internal/platform/events"
)

// SubscriptionName is the stored name of the core subscription that queues webhook deliveries.
const SubscriptionName = "integrations.webhooks"

// envelope is the body of a webhook request (docs/specs/public-api.md).
type envelope struct {
	ID         uuid.UUID       `json:"id"`
	Type       string          `json:"type"`
	Version    int16           `json:"version"`
	BusinessID uuid.UUID       `json:"business_id"`
	OutletID   *uuid.UUID      `json:"outlet_id"`
	OccurredAt time.Time       `json:"occurred_at"`
	Data       json.RawMessage `json:"data"`
}

// Subscription is the core reaction (module "", always on) that turns an outbox event into one pending
// delivery per active endpoint that asked for its type. It runs in its own transaction; a redelivery of the
// event writes nothing new because (endpoint, event) is unique.
func (s *Service) Subscription() events.Subscription {
	types := make([]string, 0, len(api.EventTypes))
	for _, o := range api.EventTypes {
		types = append(types, o.Key)
	}
	return events.Subscription{Name: SubscriptionName, Types: types, Handle: s.enqueue}
}

func (s *Service) enqueue(ctx context.Context, tx pgx.Tx, ev events.Event) error {
	q := store.New(tx)
	ids, err := q.ActiveWebhooksForEvent(ctx, store.ActiveWebhooksForEventParams{BusinessID: ev.BusinessID, EventType: ev.Type})
	if err != nil {
		return fmt.Errorf("webhooks for %s: %w", ev.Type, err)
	}
	if len(ids) == 0 {
		return nil
	}
	env := envelope{ID: ev.ID, Type: ev.Type, Version: ev.Version, BusinessID: ev.BusinessID,
		OccurredAt: ev.OccurredAt.UTC(), Data: ev.Payload}
	if ev.OutletID.Valid {
		o := ev.OutletID.UUID
		env.OutletID = &o
	}
	body, err := json.Marshal(env)
	if err != nil {
		return fmt.Errorf("webhook envelope %s: %w", ev.ID, err)
	}
	for _, endpoint := range ids {
		id, err := newID()
		if err != nil {
			return err
		}
		if _, err := q.InsertDelivery(ctx, store.InsertDeliveryParams{ID: id, BusinessID: ev.BusinessID, EndpointID: endpoint,
			EventID: ev.ID, EventType: ev.Type, Payload: body, NextAttemptAt: s.now()}); err != nil {
			return fmt.Errorf("queue webhook %s: %w", endpoint, err)
		}
	}
	return nil
}

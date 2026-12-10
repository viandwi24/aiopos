// Package events is the outbox: the core announces what happened, modules react.
//
// Publish writes an event into outbox_events inside the transaction that caused it
// (docs/architecture/events.md). The Dispatcher later hands each event to the in-process
// subscribers, every subscriber in a transaction of its own, so a failing module can never undo
// the sale that triggered it. Delivery is at least once; subscribers are idempotent because the
// delivery row and the subscriber's effect commit together.
package events

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// MaxPayloadBytes keeps events small: payloads carry ids and the values that matter, not entities.
const MaxPayloadBytes = 16 << 10

var typePattern = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)+$`)

// forbiddenKeys must never appear in a payload (events.md section 1: no PIN, token or full phone).
var forbiddenKeys = map[string]bool{
	"pin": true, "password": true, "token": true, "secret": true, "otp": true,
	"phone": true, "phone_number": true, "token_hash": true, "pin_hash": true,
}

// Event is the envelope of events.md section 1.
type Event struct {
	ID         uuid.UUID
	Type       string
	Version    int16
	BusinessID uuid.UUID
	OutletID   uuid.NullUUID
	DeviceID   uuid.NullUUID
	ActorID    uuid.NullUUID // membership id
	OccurredAt time.Time
	RecordedAt time.Time // set by the database
	Payload    json.RawMessage
}

// New builds an event with a fresh id. payload is marshalled to a JSON object.
func New(typ string, businessID uuid.UUID, payload any) (Event, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return Event{}, fmt.Errorf("event %s payload: %w", typ, err)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Event{}, fmt.Errorf("event id: %w", err)
	}
	return Event{ID: id, Type: typ, Version: 1, BusinessID: businessID, OccurredAt: time.Now().UTC(), Payload: raw}, nil
}

// Validate rejects an event that must not be stored.
func (e Event) Validate() error {
	if e.ID == uuid.Nil {
		return errors.New("event: id is required")
	}
	if e.BusinessID == uuid.Nil {
		return errors.New("event: business id is required")
	}
	if !typePattern.MatchString(e.Type) {
		return fmt.Errorf("event: type %q must look like order.paid", e.Type)
	}
	if e.Version < 1 {
		return errors.New("event: version starts at 1")
	}
	if e.OccurredAt.IsZero() {
		return errors.New("event: occurred_at is required")
	}
	if len(e.Payload) > MaxPayloadBytes {
		return fmt.Errorf("event %s: payload is %d bytes, the limit is %d", e.Type, len(e.Payload), MaxPayloadBytes)
	}
	var obj map[string]any
	if err := json.Unmarshal(e.Payload, &obj); err != nil || obj == nil {
		return fmt.Errorf("event %s: payload must be a JSON object", e.Type)
	}
	if key := forbiddenKey(obj); key != "" {
		return fmt.Errorf("event %s: payload key %q must never be published (pin, token, secret, phone)", e.Type, key)
	}
	return nil
}

func forbiddenKey(v any) string {
	switch t := v.(type) {
	case map[string]any:
		for k, child := range t {
			if forbiddenKeys[strings.ToLower(k)] {
				return k
			}
			if found := forbiddenKey(child); found != "" {
				return found
			}
		}
	case []any:
		for _, child := range t {
			if found := forbiddenKey(child); found != "" {
				return found
			}
		}
	}
	return ""
}

// Publish records e in the transaction tx, which must be the one that changes the data the event
// describes (tenant.Tx gives it). Row level security refuses a business other than the
// transaction's. Nothing is delivered until tx commits; if it rolls back, the event never existed.
func Publish(ctx context.Context, tx pgx.Tx, e Event) error {
	if err := e.Validate(); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
insert into outbox_events (id, business_id, type, version, outlet_id, device_id, actor_id, occurred_at, payload)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		e.ID, e.BusinessID, e.Type, e.Version, e.OutletID, e.DeviceID, e.ActorID, e.OccurredAt, []byte(e.Payload))
	if err != nil {
		return fmt.Errorf("publish %s: %w", e.Type, err)
	}
	return nil
}

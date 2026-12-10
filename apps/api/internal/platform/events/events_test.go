package events_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/platform/events"
)

func TestEventValidation(t *testing.T) {
	biz := uuid.New()
	bad := map[string]struct {
		typ     string
		payload any
		want    string
	}{
		"type without a dot":  {"paid", map[string]any{"a": 1}, "type"},
		"type in upper case":  {"Order.Paid", map[string]any{"a": 1}, "type"},
		"payload is an array": {"order.paid", []int{1}, "JSON object"},
		"pin in payload":      {"order.paid", map[string]any{"pin": "1234"}, "pin"},
		"nested token":        {"order.paid", map[string]any{"a": map[string]any{"Token": "x"}}, "Token"},
		"phone in a list":     {"order.paid", map[string]any{"a": []any{map[string]any{"phone": "0812"}}}, "phone"},
		"too large":           {"order.paid", map[string]any{"a": strings.Repeat("x", events.MaxPayloadBytes)}, "bytes"},
	}
	for name, c := range bad {
		t.Run(name, func(t *testing.T) {
			ev, err := events.New(c.typ, biz, c.payload)
			if err == nil {
				err = ev.Validate()
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("want an error mentioning %q, got %v", c.want, err)
			}
		})
	}
	ev, err := events.New("order.paid", biz, map[string]any{"order_id": uuid.New(), "total": 15000})
	if err != nil || ev.Validate() != nil {
		t.Fatalf("a normal event must pass: %v %v", err, ev.Validate())
	}
	if ev.Version != 1 || ev.ID == uuid.Nil || ev.OccurredAt.IsZero() {
		t.Fatalf("defaults missing: %+v", ev)
	}
}

func TestBus(t *testing.T) {
	h := func(context.Context, pgx.Tx, events.Event) error { return nil }
	b := events.NewBus()
	if err := b.Subscribe(events.Subscription{Name: "a", Types: []string{"order.paid"}, Handle: h}); err != nil {
		t.Fatal(err)
	}
	if err := b.Subscribe(events.Subscription{Name: "a", Types: []string{"order.paid"}, Handle: h}); err == nil {
		t.Fatal("a duplicate name must be refused: it is the key of the delivery record")
	}
	for name, s := range map[string]events.Subscription{
		"no handler": {Name: "b", Types: []string{"order.paid"}},
		"no types":   {Name: "c", Handle: h},
		"bad type":   {Name: "d", Types: []string{"paid"}, Handle: h},
		"no name":    {Types: []string{"order.paid"}, Handle: h},
	} {
		if err := b.Subscribe(s); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	if len(b.For("order.paid")) != 1 || len(b.For("order.voided")) != 0 {
		t.Fatal("For must match by type")
	}
}

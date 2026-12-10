package events

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/jackc/pgx/v5"
)

// Handler reacts to one event. It runs in its own tenant transaction (tx); everything it writes
// commits together with the delivery record, or not at all. Return an error to retry later.
// A handler must still be safe to call twice for the same event.
type Handler func(ctx context.Context, tx pgx.Tx, ev Event) error

// Subscription is one named reaction to a set of event types.
type Subscription struct {
	// Name is unique and stable: it is stored with each delivery. Modules use "<module key>/<name>".
	Name string
	// Module is the module that owns the subscription; "" means the core. Events reach a module
	// subscription only while the module is active for the business.
	Module string
	Types  []string
	Handle Handler
}

// Bus holds the subscriptions, registered at startup.
type Bus struct {
	mu     sync.RWMutex
	subs   []Subscription
	byName map[string]bool
}

// NewBus returns an empty bus.
func NewBus() *Bus { return &Bus{byName: map[string]bool{}} }

// Subscribe registers s.
func (b *Bus) Subscribe(s Subscription) error {
	if s.Name == "" || s.Handle == nil || len(s.Types) == 0 {
		return errors.New("events: a subscription needs a name, event types and a handler")
	}
	for _, t := range s.Types {
		if !typePattern.MatchString(t) {
			return fmt.Errorf("events: subscription %s: type %q must look like order.paid", s.Name, t)
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.byName[s.Name] {
		return fmt.Errorf("events: subscription %q is already registered", s.Name)
	}
	b.byName[s.Name] = true
	b.subs = append(b.subs, s)
	return nil
}

// For returns the subscriptions for an event type, in registration order.
func (b *Bus) For(eventType string) []Subscription {
	b.mu.RLock()
	defer b.mu.RUnlock()
	var out []Subscription
	for _, s := range b.subs {
		for _, t := range s.Types {
			if t == eventType {
				out = append(out, s)
				break
			}
		}
	}
	return out
}

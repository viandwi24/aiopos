// Package stream carries live signals to online devices (GET /v1/stream, US-144,
// docs/architecture/offline-sync.md section 4). A signal says only that something changed and where
// to look; data always comes through pull, so a device that misses a signal (offline, dropped
// stream, server restart) still converges on its next pull.
//
// Signals travel through Postgres NOTIFY on one channel: they are sent inside the writer's
// transaction and delivered only when it commits, to every API instance. Each instance keeps one
// listening connection (Hub.Listen) and fans the signals out to its subscribers by business,
// outlet and device. The change_log trigger of migration 0015 sends a "change" signal for every
// row of the log; domains send their own signals with Notify.
package stream

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Channel is the NOTIFY channel of the signals.
const Channel = "pos_stream"

// maxPayload stays under Postgres's 8000-byte limit of a NOTIFY payload.
const maxPayload = 7000

// Types of event a device may receive. The wire format is in docs/architecture/openapi.yaml (/stream).
const (
	// TypeChange: the change log has something new for this device (data {"entity": name}, or
	// {"entity": "*"} when signals may have been lost). Pull.
	TypeChange = "change"
	// TypeOpenOrderClaim: an open bill was taken, renewed or released by a device (CORE-14 rule 5).
	TypeOpenOrderClaim = "open_order.claim"
	// TypePaymentIntentStatus: the status of a QRIS payment intent changed (CORE-17, core/payments;
	// sent to the creating device only).
	TypePaymentIntentStatus = "payment_intent.status"
	// TypeDisplayState: what the cashier shows the customer (PKG-02). Sent to the customer displays of the outlet
	// only (Event.Role); never stored anywhere, a display that misses it shows the next one.
	TypeDisplayState = "display.state"
	// TypeDisplayHello: a customer display has started and asks the cashiers of the outlet to publish again.
	TypeDisplayHello = "display.hello"
	// TypeDeviceRevoked: the device was revoked; its open streams are closed at once (bye "revoked") and the event
	// is not passed on. Sent by core/devices in the transaction of the revoke.
	TypeDeviceRevoked = "device.revoked"
)

// Roles of a stream (devices.role). An empty role on an event reaches every role; on a stream it means cashier.
const (
	RoleCashier         = "cashier"
	RoleCustomerDisplay = "customer_display"
)

// Event is one signal. OutletID nil reaches every outlet of the business; DeviceID nil every
// device in scope.
type Event struct {
	Type       string     `json:"t"`
	BusinessID uuid.UUID  `json:"b"`
	OutletID   *uuid.UUID `json:"o"`
	DeviceID   *uuid.UUID `json:"dv,omitempty"`
	// Role narrows the event to the streams of devices with this role (PKG-02). Empty: every role that may get the type.
	Role string          `json:"r,omitempty"`
	Data json.RawMessage `json:"d,omitempty"`
}

// Notify sends ev when tx commits (nothing if it rolls back). The payload is small by design: ids
// and a status, never personal data.
func Notify(ctx context.Context, tx pgx.Tx, ev Event) error {
	if ev.Type == "" || ev.BusinessID == uuid.Nil {
		return errors.New("stream: event needs a type and a business")
	}
	b, err := json.Marshal(ev)
	if err != nil {
		return fmt.Errorf("stream: encode %s: %w", ev.Type, err)
	}
	if len(b) > maxPayload {
		return fmt.Errorf("stream: %s payload of %d bytes is too large", ev.Type, len(b))
	}
	if _, err := tx.Exec(ctx, "select pg_notify($1, $2)", Channel, string(b)); err != nil {
		return fmt.Errorf("stream: notify %s: %w", ev.Type, err)
	}
	return nil
}

// Stream limits (US-144). A device needs one stream; a few more cover a reconnect racing the old
// connection and a second tab. When a device opens one more, its oldest stream is closed (bye
// "replaced"). MaxStreams caps the streams of one instance: past it a new stream is refused (the
// handler answers 503 and the device retries later), so a flood of connections cannot exhaust the
// instance. Both are code constants for now (docs/PROJECT.md, assumptions).
const (
	MaxStreamsPerDevice = 3
	MaxStreams          = 5000
)

// Reasons a stream is closed by the server, sent to the device in the "bye" event.
const (
	ByeReconnect = "reconnect" // the stream reached its maximum age
	ByeReplaced  = "replaced"  // the same device opened more than MaxStreamsPerDevice streams
	ByeShutdown  = "shutdown"  // the instance is stopping
	ByeRevoked   = "revoked"   // the device was revoked (PKG-02 review: a display must not keep getting carts)
)

// ErrTooManyStreams is returned by Subscribe when the instance already holds its maximum.
var ErrTooManyStreams = errors.New("stream: too many open streams")

// Hub fans signals out to the streams open on this instance.
type Hub struct {
	log       *slog.Logger
	mu        sync.Mutex
	subs      map[*Sub]struct{}
	byDevice  map[uuid.UUID][]*Sub // oldest first
	max       int
	maxDevice int
	closed    bool
}

// NewHub returns an empty hub. Start Listen to feed it from Postgres.
func NewHub(log *slog.Logger) *Hub {
	if log == nil {
		log = slog.Default()
	}
	return &Hub{log: log, subs: map[*Sub]struct{}{}, byDevice: map[uuid.UUID][]*Sub{},
		max: MaxStreams, maxDevice: MaxStreamsPerDevice}
}

// Sub is one open stream: the events for one device.
type Sub struct {
	hub                      *Hub
	business, outlet, device uuid.UUID
	role                     string
	ch                       chan Event
	lost                     atomic.Bool
	done                     chan struct{}
	reason                   string // set before done is closed
}

// subBuffer is how many events wait for a slow stream before newer ones are dropped (and the
// stream is told to pull everything).
const subBuffer = 64

// Subscribe opens a stream for a device. Close it when the connection ends. When the device already
// has MaxStreamsPerDevice streams, its oldest is ended (Done, reason ByeReplaced). When the instance
// holds MaxStreams, or is shutting down, it returns ErrTooManyStreams.
func (h *Hub) Subscribe(business, outlet, device uuid.UUID) (*Sub, error) {
	return h.SubscribeRole(business, outlet, device, "")
}

// SubscribeRole is Subscribe for a device with a role (PKG-02). A role other than cashier only receives the signals
// that tell it to look (change) and the ones meant for its role, never the claims of open bills or payment answers.
func (h *Hub) SubscribeRole(business, outlet, device uuid.UUID, role string) (*Sub, error) {
	if role == "" {
		role = RoleCashier
	}
	s := &Sub{hub: h, business: business, outlet: outlet, device: device, role: role,
		ch: make(chan Event, subBuffer), done: make(chan struct{})}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed || len(h.subs) >= h.max {
		return nil, ErrTooManyStreams
	}
	for list := h.byDevice[device]; len(list) >= h.maxDevice; list = h.byDevice[device] {
		h.endLocked(list[0], ByeReplaced)
	}
	h.subs[s] = struct{}{}
	h.byDevice[device] = append(h.byDevice[device], s)
	return s, nil
}

// endLocked removes s from the hub and tells its handler to say bye with reason. h.mu is held.
func (h *Hub) endLocked(s *Sub, reason string) {
	if _, ok := h.subs[s]; !ok {
		return
	}
	delete(h.subs, s)
	list := h.byDevice[s.device]
	for i, o := range list {
		if o == s {
			list = append(list[:i:i], list[i+1:]...)
			break
		}
	}
	if len(list) == 0 {
		delete(h.byDevice, s.device)
	} else {
		h.byDevice[s.device] = list
	}
	s.reason = reason
	close(s.done)
}

// CloseAll ends every open stream with reason (ByeShutdown on shutdown) and refuses new ones. Call it
// before http.Server.Shutdown so the long-lived streams return instead of holding the shutdown until
// its timeout.
func (h *Hub) CloseAll(reason string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	for s := range h.subs {
		h.endLocked(s, reason)
	}
}

// Done is closed when the server ends the stream; Reason then says why.
func (s *Sub) Done() <-chan struct{} { return s.done }

// Reason is why the server ended the stream (a Bye* value); valid once Done is closed.
func (s *Sub) Reason() string {
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	return s.reason
}

// Events is the channel of the stream's events.
func (s *Sub) Events() <-chan Event { return s.ch }

// Lost reports (and clears) whether events were dropped since the last call: the stream should
// tell the device to pull.
func (s *Sub) Lost() bool { return s.lost.Swap(false) }

// Close removes the stream from the hub (the connection ended). Safe after the server ended it.
func (s *Sub) Close() {
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	s.hub.endLocked(s, "")
}

// Subscribers is the number of open streams (tests, metrics).
func (h *Hub) Subscribers() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs)
}

// Deliver hands ev to every stream in its scope without blocking: a full stream drops it and is
// marked lost.
func (h *Hub) Deliver(ev Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if ev.Type == TypeDeviceRevoked {
		for s := range h.subs {
			if s.business == ev.BusinessID && ev.DeviceID != nil && *ev.DeviceID == s.device {
				h.endLocked(s, ByeRevoked)
			}
		}
		return
	}
	for s := range h.subs {
		if s.business != ev.BusinessID ||
			(ev.OutletID != nil && *ev.OutletID != s.outlet) ||
			(ev.DeviceID != nil && *ev.DeviceID != s.device) ||
			(ev.Role != "" && ev.Role != s.role) ||
			(s.role != RoleCashier && ev.Type != TypeChange && ev.Role == "") {
			continue
		}
		select {
		case s.ch <- ev:
		default:
			s.lost.Store(true)
		}
	}
}

// resyncAll tells every stream to pull everything: signals may have been missed while the
// listening connection was down.
func (h *Hub) resyncAll() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.subs {
		s.lost.Store(true)
		select {
		case s.ch <- Event{Type: TypeChange, BusinessID: s.business, Data: json.RawMessage(`{"entity":"*"}`)}:
		default:
		}
	}
}

// Connect opens a dedicated connection for LISTEN (not one of the pool's: it is held forever).
type Connect func(ctx context.Context) (*pgx.Conn, error)

// Listen feeds the hub from Postgres until ctx ends, reconnecting with backoff. After every
// reconnect the streams are told to pull everything. ready, if not nil, is closed once the first
// LISTEN is in place.
func (h *Hub) Listen(ctx context.Context, connect Connect, ready chan<- struct{}) {
	backoff := time.Second
	first := true
	for ctx.Err() == nil {
		err := h.listenOnce(ctx, connect, func() {
			if first {
				first = false
				if ready != nil {
					close(ready)
				}
			} else {
				h.resyncAll()
			}
			backoff = time.Second
		})
		if ctx.Err() != nil {
			return
		}
		h.log.Warn("stream: listen connection lost", "err", err, "retry_in", backoff)
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, 30*time.Second)
	}
}

func (h *Hub) listenOnce(ctx context.Context, connect Connect, listening func()) error {
	conn, err := connect(ctx)
	if err != nil {
		return err
	}
	defer conn.Close(context.Background())
	if _, err := conn.Exec(ctx, "listen "+pgx.Identifier{Channel}.Sanitize()); err != nil {
		return err
	}
	listening()
	for {
		n, err := conn.WaitForNotification(ctx)
		if err != nil {
			return err
		}
		var ev Event
		if err := json.Unmarshal([]byte(n.Payload), &ev); err != nil || ev.Type == "" || ev.BusinessID == uuid.Nil {
			h.log.Warn("stream: unreadable notification dropped")
			continue
		}
		h.Deliver(ev)
	}
}

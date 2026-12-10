package devices

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/devices/api"
	"pos/api/internal/core/devices/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/stream"
)

// This file is the customer display (docs/specs/device-roles.md "Layar pelanggan"). The cashier publishes the cart it
// already computed; the server only checks its shape and passes it on as a stream signal to the customer displays of the
// same outlet. Nothing is stored and no money is computed here (hard rule 2): a display that is offline or misses
// the signal shows the next one, and asks the cashier again with display.hello when it starts.

var _ api.Roles = (*Service)(nil)

func deviceOf(ctx context.Context) (auth.Principal, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok || p.Kind != auth.KindDevice || p.BusinessID == uuid.Nil {
		return auth.Principal{}, apperr.ErrUnauthenticated // the route policy only lets a device through
	}
	return p, nil
}

func bad(field, detail string) error {
	return apperr.ErrValidation.WithDetail("Isi layar pelanggan tidak valid.").WithField(field, "invalid", detail)
}

// clean drops control and invisible format characters (a customer reads this) and trims.
func clean(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s))
}

// validDisplay checks and normalises a state. It never changes a number.
func validDisplay(st api.DisplayState) (api.DisplayState, error) {
	switch st.Phase {
	case api.PhaseIdle, api.PhaseCart, api.PhaseQRIS, api.PhaseThanks:
	default:
		return st, bad("phase", "Fase harus idle, cart, qris, atau thanks.")
	}
	if len(st.Lines) > api.MaxDisplayLines {
		return st, bad("lines", "Terlalu banyak baris.")
	}
	if st.More < 0 || st.More > 9999 {
		return st, bad("more", "Jumlah baris lain tidak valid.")
	}
	for _, v := range []int64{st.Subtotal, st.Discount, st.Total, st.Change} {
		if v < 0 {
			return st, bad("total", "Jumlah uang tidak boleh negatif.")
		}
	}
	lines := make([]api.DisplayLine, 0, len(st.Lines))
	for _, l := range st.Lines {
		l.Name, l.Qty = clean(l.Name), clean(l.Qty)
		if l.Total < 0 || utf8.RuneCountInString(l.Name) > api.MaxDisplayName || utf8.RuneCountInString(l.Qty) > api.MaxDisplayQty {
			return st, bad("lines", "Baris terlalu panjang atau bernilai negatif.")
		}
		lines = append(lines, l)
	}
	st.Lines = lines
	if st.QRIS != nil {
		if len(*st.QRIS) > api.MaxDisplayQRIS {
			return st, bad("qris", "Isi QR terlalu panjang.")
		}
		if st.Phase != api.PhaseQRIS {
			st.QRIS = nil
		}
	}
	if st.Phase == api.PhaseQRIS && (st.QRIS == nil || *st.QRIS == "") {
		return st, bad("qris", "Fase qris wajib membawa isi QR.")
	}
	return st, nil
}

// displaySignal is the data of the stream event display.state.
type displaySignal struct {
	api.DisplayState
	CashierDeviceID uuid.UUID `json:"cashier_device_id"`
	At              time.Time `json:"at"`
}

// PublishDisplay implements api.Roles.
func (s *Service) PublishDisplay(ctx context.Context, st api.DisplayState) (int, error) {
	p, err := deviceOf(ctx)
	if err != nil {
		return 0, err
	}
	st, err = validDisplay(st)
	if err != nil {
		return 0, err
	}
	if !s.limits.allow("state:"+p.DeviceID.String(), minStateGap) {
		return 0, apperr.ErrTooManyRequests.WithDetail("Layar pelanggan diperbarui terlalu sering.")
	}
	data, err := json.Marshal(displaySignal{DisplayState: st, CashierDeviceID: p.DeviceID, At: s.auth.Now()})
	if err != nil {
		return 0, err
	}
	var displays int64
	outlet := p.OutletID
	ev := stream.Event{Type: stream.TypeDisplayState, BusinessID: p.BusinessID, OutletID: &outlet, Role: stream.RoleCustomerDisplay, Data: data}
	// The size is that of the whole event as it goes through NOTIFY (Marshal escapes `&`, `<`, `>` to six bytes each),
	// so a state that fits here always fits there.
	if whole, err := json.Marshal(ev); err != nil {
		return 0, err
	} else if len(whole) > api.MaxDisplayBytes {
		return 0, api.ErrDisplayTooLarge.WithDetail("Paling besar %d byte.", api.MaxDisplayBytes)
	}
	err = s.runner.Tx(ctx, p.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		if displays, err = store.New(tx).DisplayDeviceCount(ctx, store.DisplayDeviceCountParams{BusinessID: p.BusinessID, OutletID: outlet}); err != nil {
			return err
		}
		if displays == 0 {
			return nil // nobody to show it to: no signal
		}
		return stream.Notify(ctx, tx, ev)
	})
	return int(displays), err
}

// DisplayHello implements api.Roles.
func (s *Service) DisplayHello(ctx context.Context) error {
	p, err := deviceOf(ctx)
	if err != nil {
		return err
	}
	// One hello per outlet per 10 seconds: every hello makes every cashier of the outlet publish, so a display that
	// reconnects in a loop (or a stolen token) must not multiply into the tills. The extra ones are answered as done.
	if !s.limits.allow("hello:"+p.OutletID.String(), minHelloGap) {
		return nil
	}
	return s.signal(ctx, p, stream.TypeDisplayHello, stream.RoleCashier, nil)
}

// Gaps of the display signals (PKG-02 review): a typing cashier needs a few a second, never more.
const (
	minStateGap = 100 * time.Millisecond
	minHelloGap = 10 * time.Second
)

// gaps lets a key through at most once per gap, in memory of this instance (a rate limit that is allowed to be
// per instance: it protects the tills from a flood, it is not a rule of the business).
type gaps struct {
	mu   sync.Mutex
	last map[string]time.Time
}

func (g *gaps) allow(key string, gap time.Duration) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	if g.last == nil {
		g.last = map[string]time.Time{}
	}
	if t, ok := g.last[key]; ok && now.Sub(t) < gap {
		return false
	}
	if len(g.last) > 2000 { // forget the old ones
		for k, t := range g.last {
			if now.Sub(t) > time.Minute {
				delete(g.last, k)
			}
		}
	}
	g.last[key] = now
	return true
}

// signal sends one event to the streams of a role in the outlet of the device. pg_notify only delivers when the
// transaction commits, and it is the one thing the transaction does.
func (s *Service) signal(ctx context.Context, p auth.Principal, typ, role string, data json.RawMessage) error {
	outlet := p.OutletID
	return s.runner.Tx(ctx, p.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
		return stream.Notify(ctx, tx, stream.Event{Type: typ, BusinessID: p.BusinessID, OutletID: &outlet, Role: role, Data: data})
	})
}

// ResetDisplayGaps forgets the rate limit memory of the display signals (tests that publish in quick succession).
func (s *Service) ResetDisplayGaps() {
	s.limits.mu.Lock()
	defer s.limits.mu.Unlock()
	s.limits.last = nil
}

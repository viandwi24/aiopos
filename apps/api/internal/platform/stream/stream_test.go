package stream

import (
	"testing"

	"github.com/google/uuid"
)

func TestDeliverStaysInScope(t *testing.T) {
	h := NewHub(nil)
	biz, outlet, other := uuid.New(), uuid.New(), uuid.New()
	k1, k2 := uuid.New(), uuid.New()
	a := mustSub(t, h, biz, outlet, k1)
	b := mustSub(t, h, biz, outlet, k2)
	c := mustSub(t, h, biz, other, uuid.New())
	d := mustSub(t, h, uuid.New(), outlet, uuid.New()) // another business, same outlet id
	defer func() { a.Close(); b.Close(); c.Close(); d.Close() }()

	h.Deliver(Event{Type: TypeChange, BusinessID: biz, OutletID: &outlet})                             // the outlet
	h.Deliver(Event{Type: TypeChange, BusinessID: biz})                                                // the whole business
	h.Deliver(Event{Type: TypePaymentIntentStatus, BusinessID: biz, OutletID: &outlet, DeviceID: &k1}) // one device

	for _, tc := range []struct {
		name string
		s    *Sub
		want int
	}{{"K1", a, 3}, {"K2", b, 2}, {"other outlet", c, 1}, {"other business", d, 0}} {
		if got := len(tc.s.ch); got != tc.want {
			t.Errorf("%s got %d events, want %d", tc.name, got, tc.want)
		}
	}
	a.Close()
	if n := h.Subscribers(); n != 3 {
		t.Fatalf("%d subscribers after close", n)
	}
}

func TestFullStreamIsMarkedLost(t *testing.T) {
	h := NewHub(nil)
	biz := uuid.New()
	s := mustSub(t, h, biz, uuid.New(), uuid.New())
	defer s.Close()
	for range subBuffer + 1 {
		h.Deliver(Event{Type: TypeChange, BusinessID: biz})
	}
	if !s.Lost() {
		t.Fatal("a dropped event did not mark the stream lost")
	}
	if s.Lost() {
		t.Fatal("Lost does not clear")
	}
	for range subBuffer {
		<-s.Events()
	}
	h.resyncAll()
	if ev := <-s.Events(); string(ev.Data) != `{"entity":"*"}` || !s.Lost() {
		t.Fatalf("resync sent %+v", ev)
	}
}

func mustSub(t *testing.T, h *Hub, business, outlet, device uuid.UUID) *Sub {
	t.Helper()
	s, err := h.Subscribe(business, outlet, device)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func ended(s *Sub) bool {
	select {
	case <-s.Done():
		return true
	default:
		return false
	}
}

func TestDeviceStreamLimitClosesOldest(t *testing.T) {
	h := NewHub(nil)
	biz, outlet, dev := uuid.New(), uuid.New(), uuid.New()
	subs := make([]*Sub, MaxStreamsPerDevice+1)
	for i := range subs {
		subs[i] = mustSub(t, h, biz, outlet, dev)
	}
	if !ended(subs[0]) || subs[0].Reason() != ByeReplaced {
		t.Fatalf("oldest stream not replaced: ended=%v reason=%q", ended(subs[0]), subs[0].Reason())
	}
	for _, s := range subs[1:] {
		if ended(s) {
			t.Fatal("a newer stream was closed")
		}
	}
	if n := h.Subscribers(); n != MaxStreamsPerDevice {
		t.Fatalf("%d subscribers, want %d", n, MaxStreamsPerDevice)
	}
	subs[0].Close() // the handler closes it after its bye: no effect on the others
	if n := h.Subscribers(); n != MaxStreamsPerDevice {
		t.Fatalf("%d subscribers after closing the replaced stream", n)
	}
	mustSub(t, h, biz, outlet, uuid.New()) // another device is not affected
	if ended(subs[1]) {
		t.Fatal("another device's stream replaced this one")
	}
}

func TestGlobalStreamCap(t *testing.T) {
	h := NewHub(nil)
	h.max = 2
	biz := uuid.New()
	a := mustSub(t, h, biz, uuid.New(), uuid.New())
	mustSub(t, h, biz, uuid.New(), uuid.New())
	if _, err := h.Subscribe(biz, uuid.New(), uuid.New()); err != ErrTooManyStreams {
		t.Fatalf("over the cap: %v", err)
	}
	a.Close()
	mustSub(t, h, biz, uuid.New(), uuid.New())
}

func TestCloseAllEndsStreamsForShutdown(t *testing.T) {
	h := NewHub(nil)
	biz := uuid.New()
	a := mustSub(t, h, biz, uuid.New(), uuid.New())
	b := mustSub(t, h, biz, uuid.New(), uuid.New())
	h.CloseAll(ByeShutdown)
	for _, s := range []*Sub{a, b} {
		if !ended(s) || s.Reason() != ByeShutdown {
			t.Fatalf("stream not ended for shutdown: %q", s.Reason())
		}
		s.Close()
	}
	if h.Subscribers() != 0 {
		t.Fatal("streams left after CloseAll")
	}
	if _, err := h.Subscribe(biz, uuid.New(), uuid.New()); err != ErrTooManyStreams {
		t.Fatalf("new stream during shutdown: %v", err)
	}
}

// Device roles (PKG-02): a display hears the change signals and what is meant for its role, never a till's claims.
func TestDeliverByRole(t *testing.T) {
	h := NewHub(nil)
	biz, outlet := uuid.New(), uuid.New()
	till, err := h.SubscribeRole(biz, outlet, uuid.New(), "")
	if err != nil {
		t.Fatal(err)
	}
	cust, _ := h.SubscribeRole(biz, outlet, uuid.New(), RoleCustomerDisplay)
	kiosk, _ := h.SubscribeRole(biz, outlet, uuid.New(), "kiosk")
	defer func() { till.Close(); cust.Close(); kiosk.Close() }()

	h.Deliver(Event{Type: TypeChange, BusinessID: biz, OutletID: &outlet})
	h.Deliver(Event{Type: TypeOpenOrderClaim, BusinessID: biz, OutletID: &outlet})
	h.Deliver(Event{Type: TypeDisplayState, BusinessID: biz, OutletID: &outlet, Role: RoleCustomerDisplay})
	h.Deliver(Event{Type: TypeDisplayHello, BusinessID: biz, OutletID: &outlet, Role: RoleCashier})

	for _, tc := range []struct {
		name string
		s    *Sub
		want int
	}{{"till: change, claim, hello", till, 3}, {"customer display: change, state", cust, 2}, {"kiosk: change", kiosk, 1}} {
		if got := len(tc.s.ch); got != tc.want {
			t.Errorf("%s got %d events, want %d", tc.name, got, tc.want)
		}
	}
}

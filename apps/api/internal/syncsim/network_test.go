package syncsim

import (
	"bytes"
	"io"
	"math/rand/v2"
	"net/http"
	"testing"
	"time"
)

type fixed struct{ n, calls int }

func (f *fixed) RoundTrip(*http.Request) (*http.Response, error) {
	f.calls++
	return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(make([]byte, f.n)))}, nil
}

func send(t *testing.T, l *link, size int) error {
	t.Helper()
	req, _ := http.NewRequest("POST", "http://x/", bytes.NewReader(make([]byte, size)))
	resp, err := l.RoundTrip(req)
	if err == nil {
		resp.Body.Close()
	}
	return err
}

func TestLinkDelayFollowsTheProfile(t *testing.T) {
	var st LinkStats
	l := &link{next: &fixed{n: 200_000}, p: Profile{RTT: 300 * time.Millisecond, UpRate: 100_000, DownRate: 200_000}, rng: rand.New(rand.NewPCG(1, 1)), sleep: Virtual{}, stats: &st}
	if err := send(t, l, 50_000); err != nil {
		t.Fatal(err)
	}
	// 300 ms + 50 KB at 100 KB/s (500 ms) + 200 KB at 200 KB/s (1 s)
	if want := 1800 * time.Millisecond; st.LinkTime != want {
		t.Fatalf("link time = %s, want %s", st.LinkTime, want)
	}
	if st.BytesUp != 50_000 || st.BytesDown != 200_000 || st.Requests != 1 {
		t.Fatalf("stats = %+v", st)
	}
}

func TestLinkLossHitsBothSidesAndRepeatsWithTheSeed(t *testing.T) {
	run := func() (LinkStats, int) {
		var st LinkStats
		srv := &fixed{n: 10}
		l := &link{next: srv, p: Profile{Timeout: 5 * time.Second, DropRate: 0.5}, rng: rand.New(rand.NewPCG(7, 7)), sleep: Virtual{}, stats: &st}
		for i := 0; i < 400; i++ {
			_ = send(t, l, 10)
		}
		return st, srv.calls
	}
	a, callsA := run()
	b, callsB := run()
	if a != b || callsA != callsB {
		t.Fatalf("same seed, different run: %+v vs %+v", a, b)
	}
	if a.LostBefore < 50 || a.LostAfter < 50 {
		t.Fatalf("loss is one-sided or missing: %+v", a)
	}
	// A request lost on the way there never reaches the server; one lost on the way back did.
	if callsA != a.Requests-a.LostBefore {
		t.Fatalf("server saw %d calls, want %d", callsA, a.Requests-a.LostBefore)
	}
}

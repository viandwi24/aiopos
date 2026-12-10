// Package syncsim is the sync simulation harness (offline-sync.md section 8, test 1): virtual
// devices push to the real HTTP API over a lossy, slow link, resend what they did not see
// acknowledged, send some mutations twice and out of order, and the caller then checks that the
// server holds exactly what was sent.
//
// Everything random comes from one seed, split per device, so a run repeats exactly. The package
// only speaks HTTP: it imports no server code.
package syncsim

import (
	"bytes"
	"errors"
	"io"
	"math/rand/v2"
	"net/http"
	"time"
)

// Profile describes a link. Rates are bytes per second.
type Profile struct {
	Name     string
	RTT      time.Duration // round trip of an empty request
	UpRate   int           // device to server
	DownRate int           // server to device
	DropRate float64       // share of requests that fail in flight (half lost on the way there, half on the way back)
	Timeout  time.Duration // what a lost request costs the device before it notices
}

// ThreeG is the NFR-05 link: 300 ms round trip, 750 kbit/s up, 1.6 Mbit/s down, one request in
// seven lost, 5 s to notice a loss.
var ThreeG = Profile{Name: "3g", RTT: 300 * time.Millisecond, UpRate: 94_000, DownRate: 200_000, DropRate: 1.0 / 7, Timeout: 5 * time.Second}

// Perfect has no delay and no loss (a baseline).
var Perfect = Profile{Name: "perfect"}

// Sleeper waits for d of simulated link time. Virtual only counts it; Real also waits.
type Sleeper interface{ Sleep(d time.Duration) }

// Virtual advances no clock: the link time is only added up, so a long simulated day runs fast.
type Virtual struct{}

// Sleep implements Sleeper.
func (Virtual) Sleep(time.Duration) {}

// Real waits for real, so wall-clock time measures the simulated link.
type Real struct{}

// Sleep implements Sleeper.
func (Real) Sleep(d time.Duration) { time.Sleep(d) }

// ErrLost is what the device sees when the link loses a request or its answer.
var ErrLost = errors.New("syncsim: link lost the request")

// LinkStats counts what one link did.
type LinkStats struct {
	Requests   int
	LostBefore int // the server never saw it
	LostAfter  int // the server processed it, the answer was lost
	BytesUp    int
	BytesDown  int
	LinkTime   time.Duration // simulated time spent on the link, losses included
}

// link is an http.RoundTripper that adds the profile's delay and loss in front of next.
type link struct {
	next  http.RoundTripper
	p     Profile
	rng   *rand.Rand
	sleep Sleeper
	stats *LinkStats
}

func (l *link) wait(d time.Duration) {
	l.stats.LinkTime += d
	l.sleep.Sleep(d)
}

// RoundTrip implements http.RoundTripper.
func (l *link) RoundTrip(req *http.Request) (*http.Response, error) {
	var body []byte
	if req.Body != nil {
		b, err := io.ReadAll(req.Body)
		_ = req.Body.Close()
		if err != nil {
			return nil, err
		}
		body = b
		req = req.Clone(req.Context())
		req.Body = io.NopCloser(bytes.NewReader(body))
		req.ContentLength = int64(len(body))
	}
	l.stats.Requests++
	l.stats.BytesUp += len(body)

	// Two draws per request, always, so the sequence does not depend on what the server answered.
	lost := l.rng.Float64() < l.p.DropRate
	beforeServer := l.rng.Float64() < 0.5

	if lost && beforeServer {
		l.stats.LostBefore++
		l.wait(l.p.Timeout)
		return nil, ErrLost
	}
	resp, err := l.next.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	payload, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		return nil, err
	}
	if lost {
		l.stats.LostAfter++
		l.wait(l.p.Timeout)
		return nil, ErrLost
	}
	l.stats.BytesDown += len(payload)
	d := l.p.RTT
	if l.p.UpRate > 0 {
		d += time.Duration(float64(len(body)) / float64(l.p.UpRate) * float64(time.Second))
	}
	if l.p.DownRate > 0 {
		d += time.Duration(float64(len(payload)) / float64(l.p.DownRate) * float64(time.Second))
	}
	l.wait(d)
	resp.Body = io.NopCloser(bytes.NewReader(payload))
	resp.ContentLength = int64(len(payload))
	return resp, nil
}

package syncsim

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http"
	"sort"
	"time"

	"github.com/google/uuid"
)

// Mutation is what a virtual device keeps in its outbox, in the wire format of POST /v1/sync/push.
type Mutation struct {
	ID        uuid.UUID       `json:"mutation_id"`
	DeviceSeq int64           `json:"device_seq"`
	Type      string          `json:"type"`
	CreatedAt time.Time       `json:"created_at"`
	ActorID   uuid.UUID       `json:"actor_id"`
	Payload   json.RawMessage `json:"payload"`
}

// Config is one simulation run.
type Config struct {
	Seed      uint64
	Devices   []DeviceSpec // tokens of the devices to run, one virtual device each
	PerDevice int          // mutations each device creates
	Batch     int          // mutations per push (the server allows 200)
	Link      Profile
	Sleeper   Sleeper
	Transport http.RoundTripper // the server: usually a handler wrapped by httptest
	BaseURL   string
	Actor     uuid.UUID // membership id put in every mutation
	// Base is the "now" of the simulated day; created_at of mutation n is Base + n*100ms, so the
	// payloads (and therefore the bytes on the link) do not depend on the wall clock.
	Base time.Time
	// DuplicateRate is the chance that a push also carries a mutation the server already acknowledged.
	DuplicateRate float64
	// ShuffleRate is the chance that a push is sent out of device_seq order.
	ShuffleRate float64
}

// DeviceSpec names one virtual device.
type DeviceSpec struct {
	Name  string
	Token string
}

// DeviceReport is what one virtual device saw.
type DeviceReport struct {
	Name           string
	Created        int
	Pushes         int // requests that got an answer
	Link           LinkStats
	DuplicatesSent int // acknowledged mutations deliberately sent again
	Shuffled       int // pushes sent out of order
	Applied        int
	Duplicate      int // answers "duplicate" (resends of mutations the server had)
	NeedsReview    int
	Rejected       int
	Retry          int
	Mutations      []Mutation // everything the device created, in device_seq order
}

// Report is the outcome of a run.
type Report struct {
	Devices []DeviceReport
	// LinkTime is the longest simulated link time of any device: devices run in parallel, so the
	// day's sync lasts as long as the slowest one.
	LinkTime time.Duration
	// Wall is the real elapsed time. With Real it is close to LinkTime plus server work.
	Wall time.Duration
}

// Run lets every device create its mutations and push them until the server has acknowledged all
// of them. It returns when every outbox is empty or ctx ends.
func Run(ctx context.Context, cfg Config) (Report, error) {
	if cfg.Sleeper == nil {
		cfg.Sleeper = Virtual{}
	}
	if cfg.Batch <= 0 {
		cfg.Batch = 50
	}
	start := time.Now()
	reports := make([]DeviceReport, len(cfg.Devices))
	errc := make(chan error, len(cfg.Devices))
	for i, spec := range cfg.Devices {
		go func() {
			r, err := runDevice(ctx, cfg, i, spec)
			reports[i] = r
			errc <- err
		}()
	}
	var firstErr error
	for range cfg.Devices {
		if err := <-errc; err != nil && firstErr == nil {
			firstErr = err
		}
	}
	rep := Report{Devices: reports, Wall: time.Since(start)}
	for _, d := range reports {
		if d.Link.LinkTime > rep.LinkTime {
			rep.LinkTime = d.Link.LinkTime
		}
	}
	return rep, firstErr
}

func newRand(seed uint64, device int) *rand.Rand {
	return rand.New(rand.NewPCG(seed, uint64(device)+1))
}

func randUUID(r *rand.Rand) uuid.UUID {
	var b [16]byte
	binary.BigEndian.PutUint64(b[:8], r.Uint64())
	binary.BigEndian.PutUint64(b[8:], r.Uint64())
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return uuid.UUID(b)
}

// Types the simulation creates and their share (the rest are device.heartbeat).
const (
	TypeOrder = "order.complete"
	TypeCash  = "cash.movement"
	TypeBeat  = "device.heartbeat"
)

func makeMutation(r *rand.Rand, cfg Config, seq int64) Mutation {
	m := Mutation{ID: randUUID(r), DeviceSeq: seq, ActorID: cfg.Actor, CreatedAt: cfg.Base.Add(time.Duration(seq) * 100 * time.Millisecond).UTC()}
	switch n := r.IntN(100); {
	case n < 70:
		m.Type = TypeOrder
		// An order of a few lines, about 1 KB: the size of a real one for the link model.
		lines := make([]map[string]any, 2+r.IntN(5))
		for i := range lines {
			lines[i] = map[string]any{"line_id": randUUID(r), "product_id": randUUID(r), "name": fmt.Sprintf("Menu %d", r.IntN(80)), "qty": 1 + r.IntN(3), "unit_price": 5000 * (1 + r.IntN(12)), "note": ""}
		}
		m.Payload = mustJSON(map[string]any{"order_id": randUUID(r), "lines": lines, "payments": []map[string]any{{"method": "cash", "amount": 5000 * (1 + r.IntN(40))}}})
	case n < 90:
		m.Type = TypeCash
		m.Payload = mustJSON(map[string]any{"kind": "cash_out", "amount": 1000 * (1 + r.IntN(100)), "reason": "beli es batu"})
	default:
		m.Type = TypeBeat
		m.Payload = mustJSON(map[string]any{"app_version": "0.1.0", "pending_mutations": r.IntN(300)})
	}
	return m
}

func mustJSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

type pushResponse struct {
	Results []struct {
		MutationID uuid.UUID `json:"mutation_id"`
		Result     string    `json:"result"`
		Code       string    `json:"code"`
	} `json:"results"`
}

func runDevice(ctx context.Context, cfg Config, index int, spec DeviceSpec) (DeviceReport, error) {
	rng := newRand(cfg.Seed, index)
	rep := DeviceReport{Name: spec.Name}
	netRng := newRand(cfg.Seed^0x9e3779b97f4a7c15, index)

	for seq := int64(1); seq <= int64(cfg.PerDevice); seq++ {
		rep.Mutations = append(rep.Mutations, makeMutation(rng, cfg, seq))
	}
	rep.Created = len(rep.Mutations)

	client := &http.Client{Transport: &link{next: cfg.Transport, p: cfg.Link, rng: netRng, sleep: cfg.Sleeper, stats: &rep.Link}}
	pending := append([]Mutation(nil), rep.Mutations...) // the outbox, in device_seq order
	var acked []Mutation
	failures := 0

	for len(pending) > 0 {
		if err := ctx.Err(); err != nil {
			return rep, err
		}
		n := min(cfg.Batch, len(pending))
		batch := append([]Mutation(nil), pending[:n]...)
		if len(acked) > 0 && rng.Float64() < cfg.DuplicateRate {
			// A device that did not see the answer sends it again; here it also happens when it did.
			dup := acked[rng.IntN(len(acked))]
			batch = append(batch, dup)
			rep.DuplicatesSent++
		}
		if rng.Float64() < cfg.ShuffleRate {
			rng.Shuffle(len(batch), func(i, j int) { batch[i], batch[j] = batch[j], batch[i] })
			rep.Shuffled++
		}

		resp, err := push(ctx, client, cfg.BaseURL, spec.Token, batch)
		if err != nil {
			failures++
			// Wait 1 s, 2 s, 4 s, then 8 s between tries ("jeda bertambah", offline-sync.md section 3).
			pause := min(time.Second<<min(failures-1, 3), 8*time.Second)
			rep.Link.LinkTime += pause
			cfg.Sleeper.Sleep(pause)
			continue
		}
		failures = 0
		rep.Pushes++

		done := map[uuid.UUID]bool{}
		for _, r := range resp.Results {
			switch r.Result {
			case "applied":
				rep.Applied++
				done[r.MutationID] = true
			case "duplicate":
				rep.Duplicate++
				done[r.MutationID] = true
			case "needs_review":
				rep.NeedsReview++
				done[r.MutationID] = true
			case "rejected":
				rep.Rejected++
				done[r.MutationID] = true
			default:
				rep.Retry++
			}
		}
		keep := pending[:0]
		for _, m := range pending {
			if done[m.ID] {
				acked = append(acked, m)
			} else {
				keep = append(keep, m)
			}
		}
		pending = keep
	}
	sort.Slice(rep.Mutations, func(i, j int) bool { return rep.Mutations[i].DeviceSeq < rep.Mutations[j].DeviceSeq })
	return rep, nil
}

func push(ctx context.Context, c *http.Client, baseURL, token string, batch []Mutation) (pushResponse, error) {
	body, err := json.Marshal(map[string]any{"mutations": batch})
	if err != nil {
		return pushResponse{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/v1/sync/push", bytes.NewReader(body))
	if err != nil {
		return pushResponse{}, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.Do(req)
	if err != nil {
		return pushResponse{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return pushResponse{}, fmt.Errorf("push: status %d", resp.StatusCode)
	}
	var out pushResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return pushResponse{}, err
	}
	return out, nil
}

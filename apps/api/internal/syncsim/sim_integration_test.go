//go:build integration

package syncsim_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	coresync "pos/api/internal/core/sync"
	"pos/api/internal/core/sync/api"
	apihttp "pos/api/internal/http"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/dbtest"
	"pos/api/internal/platform/tenant"
	"pos/api/internal/syncsim"
)

var base = time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)

// rig is a real API server on a fresh database with two paired devices of one business.
type rig struct {
	db      *dbtest.DB
	srv     *httptest.Server
	biz     uuid.UUID
	devices []syncsim.DeviceSpec
	ids     []uuid.UUID // device ids, same order
}

func newRig(t *testing.T) *rig {
	t.Helper()
	ctx := context.Background()
	d := dbtest.New(t)
	r := &rig{db: d, biz: uuid.New()}

	cat, err := dbtest.LoadCatalog(ctx, d.Owner)
	if err != nil {
		t.Fatal(err)
	}
	if err := dbtest.NewGenerator(cat, nil).Seed(ctx, d.Owner, r.biz); err != nil {
		t.Fatal(err)
	}
	// Resolutions are append-only (a delete trigger refuses them); truncate does not fire it.
	if _, err := d.Owner.Exec(ctx, "truncate sync_review_resolutions"); err != nil {
		t.Fatal(err)
	}
	for _, tb := range []string{"change_log", "sync_held_mutations", "sync_receipts"} {
		if _, err := d.Owner.Exec(ctx, "delete from "+tb); err != nil {
			t.Fatal(err)
		}
	}
	// Device 1 is the seeded one; device 2 is a copy of it with its own code.
	tok1, hash1 := auth.NewDeviceToken()
	tok2, hash2 := auth.NewDeviceToken()
	if _, err := d.Owner.Exec(ctx, `update devices set token_hash = $2 where business_id = $1`, r.biz, hash1); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Owner.Exec(ctx, `
		insert into devices (id, business_id, outlet_id, code, name, role, platform, token_hash, paired_by)
		select gen_random_uuid(), business_id, outlet_id, 'K98', 'Kasir 2', 'cashier', 'android', $2, paired_by
		from devices where business_id = $1`, r.biz, hash2); err != nil {
		t.Fatal(err)
	}
	r.devices = []syncsim.DeviceSpec{{Name: "K1", Token: tok1}, {Name: "K2", Token: tok2}}
	rows, err := d.Owner.Query(ctx, `select id from devices where business_id = $1 order by (token_hash = $2) desc`, r.biz, hash1)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		r.ids = append(r.ids, id)
	}
	rows.Close()

	runner := tenant.New(d.App)
	authSvc, err := auth.New(runner, &auth.CaptureSender{}, nil, auth.Config{Secret: []byte(strings.Repeat("s", 32)), Argon: auth.TestArgon})
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	sync := coresync.New(runner, log)
	sync.SetClock(func() time.Time { return base }) // a fixed clock keeps answers byte-identical between runs
	// The domain handlers do not exist yet: stand in with ones that record the effect as a change,
	// in the receipt's transaction. A mutation applied twice would show up as two changes.
	record := func(entity string) api.Handler {
		return api.HandlerFunc(func(ctx context.Context, tx pgx.Tx, d api.Device, m api.Mutation) (api.Verdict, error) {
			_, err := tx.Exec(ctx, `insert into change_log (business_id, outlet_id, entity, entity_id, op) values ($1, $2, $3, $4, 'upsert')`, d.BusinessID, d.OutletID, entity, m.ID)
			return api.Verdict{}, err
		})
	}
	sync.Register(syncsim.TypeOrder, record("order"))
	sync.Register(syncsim.TypeCash, record("cash_movement"))

	r.srv = httptest.NewServer(apihttp.New(apihttp.Deps{Log: log, API: gen.Unimplemented{}, Auth: authSvc, Sync: sync}))
	t.Cleanup(r.srv.Close)
	return r
}

func (r *rig) config(seed uint64, perDevice int, link syncsim.Profile, sl syncsim.Sleeper) syncsim.Config {
	return syncsim.Config{
		Seed: seed, Devices: r.devices, PerDevice: perDevice, Batch: 50, Link: link, Sleeper: sl,
		Transport: http.DefaultTransport, BaseURL: r.srv.URL, Actor: uuid.MustParse("0193a6f2-0000-7000-8000-000000000001"),
		Base: base.Add(-5 * time.Minute), DuplicateRate: 0.3, ShuffleRate: 0.3,
	}
}

// pullAll reads the whole change log through the API, as a device that just paired would.
func (r *rig) pullAll(t *testing.T, token string) []string {
	t.Helper()
	var ids []string
	cursor := int64(0)
	for {
		req, _ := http.NewRequest("GET", fmt.Sprintf("%s/v1/sync/pull?cursor=%d&limit=100", r.srv.URL, cursor), nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var page struct {
			Changes []struct {
				Seq      int64  `json:"seq"`
				EntityID string `json:"entity_id"`
			} `json:"changes"`
			Cursor  int64 `json:"cursor"`
			HasMore bool  `json:"has_more"`
		}
		err = json.NewDecoder(resp.Body).Decode(&page)
		resp.Body.Close()
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("pull: %d %v", resp.StatusCode, err)
		}
		for _, c := range page.Changes {
			if c.Seq <= cursor {
				t.Fatalf("pull went backwards: %d after %d", c.Seq, cursor)
			}
			ids = append(ids, c.EntityID)
		}
		cursor = page.Cursor
		if !page.HasMore {
			return ids
		}
	}
}

// verify checks the server against what the devices created: the expected end state, computed from
// the devices' own outboxes, not from anything the server said.
func (r *rig) verify(t *testing.T, rep syncsim.Report) {
	t.Helper()
	ctx := context.Background()

	total, withEffect := 0, map[string]bool{}
	for i, dev := range rep.Devices {
		if dev.Created == 0 {
			t.Fatalf("%s created nothing", dev.Name)
		}
		total += dev.Created
		for _, m := range dev.Mutations {
			if m.Type != syncsim.TypeBeat {
				withEffect[m.ID.String()] = true
			}
			var seq int64
			var result string
			err := r.db.Owner.QueryRow(ctx, `select device_seq, result from sync_receipts where mutation_id = $1 and device_id = $2`, m.ID, r.ids[i]).Scan(&seq, &result)
			if err != nil {
				t.Fatalf("%s: mutation %d (%s) has no receipt: %v", dev.Name, m.DeviceSeq, m.ID, err)
			}
			if seq != m.DeviceSeq || result != "applied" {
				t.Fatalf("%s: receipt of %d = seq %d, %s", dev.Name, m.DeviceSeq, seq, result)
			}
		}
	}

	var receipts int
	if err := r.db.Owner.QueryRow(ctx, `select count(*) from sync_receipts where business_id = $1`, r.biz).Scan(&receipts); err != nil {
		t.Fatal(err)
	}
	if receipts != total {
		t.Fatalf("%d receipts for %d mutations: something was recorded that nobody created", receipts, total)
	}

	// Every effect exactly once.
	rows, err := r.db.Owner.Query(ctx, `select entity_id::text from change_log where business_id = $1`, r.biz)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]int{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		seen[id]++
	}
	rows.Close()
	if len(seen) != len(withEffect) {
		t.Fatalf("%d changes recorded, want %d", len(seen), len(withEffect))
	}
	for id, n := range seen {
		if n != 1 || !withEffect[id] {
			t.Fatalf("change %s recorded %d times (expected: %v)", id, n, withEffect[id])
		}
	}

	// And the other side agrees: a device pulling from scratch gets the same set.
	pulled := map[string]bool{}
	for _, id := range r.pullAll(t, r.devices[0].Token) {
		if pulled[id] {
			t.Fatalf("pull returned %s twice", id)
		}
		pulled[id] = true
	}
	if !reflect.DeepEqual(pulled, withEffect) {
		t.Fatalf("pull returned %d entities, want %d", len(pulled), len(withEffect))
	}
}

// chaos is what the short run must have actually exercised, so a green run means something.
func chaos(t *testing.T, rep syncsim.Report) {
	t.Helper()
	var lostBefore, lostAfter, dupSent, dupAnswers, shuffled int
	for _, d := range rep.Devices {
		lostBefore += d.Link.LostBefore
		lostAfter += d.Link.LostAfter
		dupSent += d.DuplicatesSent
		dupAnswers += d.Duplicate
		shuffled += d.Shuffled
		if d.Rejected+d.NeedsReview != 0 {
			t.Errorf("%s: %d rejected, %d needs_review: a clean run has none", d.Name, d.Rejected, d.NeedsReview)
		}
	}
	if lostBefore == 0 || lostAfter == 0 || dupSent == 0 || dupAnswers == 0 || shuffled == 0 {
		t.Errorf("the run did not exercise the failure modes: lost before=%d after=%d, duplicates sent=%d answered=%d, shuffled=%d",
			lostBefore, lostAfter, dupSent, dupAnswers, shuffled)
	}
}

func flaky() syncsim.Profile {
	p := syncsim.ThreeG
	p.DropRate = 0.3
	return p
}

// The short version, part of `bun run check`: two devices, 60 mutations each, a 30% lossy link,
// duplicates and out-of-order batches.
func TestSyncSimulationShort(t *testing.T) {
	r := newRig(t)
	rep, err := syncsim.Run(context.Background(), r.config(20261208, 60, flaky(), syncsim.Virtual{}))
	if err != nil {
		t.Fatal(err)
	}
	r.verify(t, rep)
	chaos(t, rep)
	t.Logf("short run: link time %s, wall %s", rep.LinkTime.Round(time.Millisecond), rep.Wall.Round(time.Millisecond))
}

// The same seed gives the same run, byte for byte on the link and count for count in the answers.
func TestSyncSimulationIsDeterministic(t *testing.T) {
	summary := func(seed uint64) []string {
		r := newRig(t)
		rep, err := syncsim.Run(context.Background(), r.config(seed, 40, flaky(), syncsim.Virtual{}))
		if err != nil {
			t.Fatal(err)
		}
		r.verify(t, rep)
		var out []string
		for _, d := range rep.Devices {
			ids := make([]string, len(d.Mutations))
			for i, m := range d.Mutations {
				ids[i] = m.ID.String()
			}
			out = append(out, fmt.Sprintf("%s created=%d pushes=%d link=%+v dup=%d shuf=%d applied=%d dupAns=%d retry=%d ids=%v",
				d.Name, d.Created, d.Pushes, d.Link, d.DuplicatesSent, d.Shuffled, d.Applied, d.Duplicate, d.Retry, ids))
		}
		return append(out, rep.LinkTime.String())
	}
	a, b := summary(42), summary(42)
	if !reflect.DeepEqual(a, b) {
		t.Fatalf("two runs with seed 42 differ:\n%v\n%v", a, b)
	}
	// A different seed is a different day.
	if c := summary(43); reflect.DeepEqual(a, c) {
		t.Fatal("seeds 42 and 43 produced the same run")
	}
}

// NFR-05: a full day, 500 mutations on each of two devices, over the 3G link must sync in under 60 s.
// The link time is simulated (see syncsim.Profile), summed per device; the slowest device counts.
// It runs in virtual time (about a second); set SYNC_SIM_REAL=1 to wait for real (about a minute),
// and wall-clock time measures it.
func TestSyncSimulation500On3G(t *testing.T) {
	var sl syncsim.Sleeper = syncsim.Virtual{}
	if os.Getenv("SYNC_SIM_REAL") != "" {
		sl = syncsim.Real{}
	}
	r := newRig(t)
	link := syncsim.ThreeG
	link.DropRate = 0.25 // harsher than the profile's default: one request in four is lost
	cfg := r.config(20261208, 500, link, sl)
	rep, err := syncsim.Run(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	r.verify(t, rep)
	for _, d := range rep.Devices {
		t.Logf("%s: %d mutations, %d pushes, %d lost (%d before, %d after), %d resent as duplicates, %d duplicate answers, %d KB up, link time %s",
			d.Name, d.Created, d.Pushes, d.Link.LostBefore+d.Link.LostAfter, d.Link.LostBefore, d.Link.LostAfter, d.DuplicatesSent, d.Duplicate, d.Link.BytesUp/1024, d.Link.LinkTime.Round(time.Millisecond))
	}
	t.Logf("3G, 2 x 500 mutations: link time %s, wall %s", rep.LinkTime.Round(time.Millisecond), rep.Wall.Round(time.Millisecond))
	if rep.LinkTime >= 60*time.Second {
		t.Fatalf("link time %s, want under 60 s (NFR-05)", rep.LinkTime)
	}
	if _, real := sl.(syncsim.Real); real && rep.Wall >= 60*time.Second {
		t.Fatalf("wall time %s, want under 60 s (NFR-05)", rep.Wall)
	}
}

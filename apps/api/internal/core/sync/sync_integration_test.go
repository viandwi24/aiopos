//go:build integration

package sync_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	coresync "pos/api/internal/core/sync"
	"pos/api/internal/core/sync/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/dbtest"
	"pos/api/internal/platform/tenant"
)

var base = time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)

type world struct {
	db     *dbtest.DB
	svc    *coresync.Service
	d      api.Device // a device of business 1
	other  api.Device // a device of business 2
	outlet uuid.UUID
}

func newWorld(t *testing.T) *world {
	t.Helper()
	ctx := context.Background()
	d := dbtest.New(t)
	cat, err := dbtest.LoadCatalog(ctx, d.Owner)
	if err != nil {
		t.Fatal(err)
	}
	g := dbtest.NewGenerator(cat, nil)
	w := &world{db: d}
	devs := make([]api.Device, 2)
	for i := range devs {
		biz := uuid.New()
		if err := g.Seed(ctx, d.Owner, biz); err != nil {
			t.Fatal(err)
		}
		devs[i].BusinessID = biz
		devs[i].Role = api.RoleCashier
		if err := d.Owner.QueryRow(ctx, `select id, outlet_id from devices where business_id = $1`, biz).Scan(&devs[i].ID, &devs[i].OutletID); err != nil {
			t.Fatal(err)
		}
	}
	// The generator filled every table; the tests start from an empty log and no receipts.
	// Resolutions are append-only (a delete trigger refuses them); truncate does not fire it.
	if _, err := d.Owner.Exec(ctx, "truncate sync_review_resolutions"); err != nil {
		t.Fatal(err)
	}
	for _, tb := range []string{"change_log", "sync_held_mutations", "sync_receipts"} {
		if _, err := d.Owner.Exec(ctx, "delete from "+tb); err != nil {
			t.Fatal(err)
		}
	}
	w.d, w.other, w.outlet = devs[0], devs[1], devs[0].OutletID
	w.svc = coresync.New(tenant.New(d.App), nil)
	w.svc.SetClock(func() time.Time { return base })
	// A domain handler that records its effect as a change, in the receipt's transaction.
	w.svc.Register("order.complete", api.HandlerFunc(func(ctx context.Context, tx pgx.Tx, d api.Device, m api.Mutation) (api.Verdict, error) {
		var p struct {
			Fail   string `json:"fail"`
			Review bool   `json:"review"`
		}
		_ = json.Unmarshal(m.Payload, &p)
		if _, err := tx.Exec(ctx, `insert into change_log (business_id, outlet_id, entity, entity_id, op) values ($1, $2, 'order', $3, 'upsert')`, d.BusinessID, d.OutletID, m.ID); err != nil {
			return api.Verdict{}, err
		}
		switch p.Fail {
		case "invalid":
			return api.Verdict{}, apperr.New(apperr.KindUnprocessable, "total_invalid", "Total tidak valid")
		case "temporary":
			return api.Verdict{}, fmt.Errorf("database is on fire")
		}
		return api.Verdict{NeedsReview: p.Review, Code: "total_mismatch"}, nil
	}))
	return w
}

func mut(seq int64, typ, payload string) api.Mutation {
	return api.Mutation{ID: uuid.New(), DeviceSeq: seq, Type: typ, CreatedAt: base.Add(-time.Minute), ActorID: uuid.New(), Payload: json.RawMessage(payload)}
}

func (w *world) push(t *testing.T, d api.Device, ms ...api.Mutation) []api.Result {
	t.Helper()
	res, _, err := w.svc.Push(context.Background(), d, ms)
	if err != nil {
		t.Fatalf("push: %v", err)
	}
	if len(res) != len(ms) {
		t.Fatalf("%d results for %d mutations", len(res), len(ms))
	}
	return res
}

func (w *world) count(t *testing.T, q string, args ...any) int {
	t.Helper()
	var n int
	if err := w.db.Owner.QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func want(t *testing.T, r api.Result, o api.Outcome, code string) {
	t.Helper()
	if r.Outcome != o || r.Code != code {
		t.Fatalf("result = %s/%q, want %s/%q", r.Outcome, r.Code, o, code)
	}
}

func TestPushAppliesOnceAndRepeatIsDuplicate(t *testing.T) {
	w := newWorld(t)
	m := mut(1, "order.complete", `{}`)

	want(t, w.push(t, w.d, m)[0], api.Applied, "")
	for i := 0; i < 3; i++ {
		want(t, w.push(t, w.d, m)[0], api.Duplicate, "")
	}
	if n := w.count(t, `select count(*) from change_log where entity_id = $1`, m.ID); n != 1 {
		t.Fatalf("the mutation ran %d times, want 1", n)
	}
	if n := w.count(t, `select count(*) from sync_receipts where mutation_id = $1 and result = 'applied'`, m.ID); n != 1 {
		t.Fatalf("receipts = %d, want 1", n)
	}
}

func TestTheSameMutationTwiceInOneBatch(t *testing.T) {
	w := newWorld(t)
	m := mut(1, "order.complete", `{}`)
	res := w.push(t, w.d, m, m)
	want(t, res[0], api.Applied, "")
	want(t, res[1], api.Duplicate, "")
}

func TestBatchIsAppliedInDeviceSeqOrderButAnsweredInRequestOrder(t *testing.T) {
	w := newWorld(t)
	a, b, c := mut(3, "order.complete", `{}`), mut(1, "order.complete", `{}`), mut(2, "order.complete", `{}`)
	res := w.push(t, w.d, a, b, c)
	for i, m := range []api.Mutation{a, b, c} {
		if res[i].MutationID != m.ID || res[i].Outcome != api.Applied {
			t.Fatalf("result %d = %+v", i, res[i])
		}
	}
	var order []int64
	rows, err := w.db.Owner.Query(context.Background(), `select device_seq from sync_receipts where device_id = $1 order by received_at, device_seq`, w.d.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var s int64
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		order = append(order, s)
	}
	if len(order) != 3 || order[0] != 1 || order[1] != 2 || order[2] != 3 {
		t.Fatalf("seq order = %v", order)
	}
}

func TestGapsInDeviceSeqAreStillApplied(t *testing.T) {
	w := newWorld(t)
	res := w.push(t, w.d, mut(1840, "order.complete", `{}`), mut(1843, "order.complete", `{}`))
	want(t, res[0], api.Applied, "")
	want(t, res[1], api.Applied, "")
}

func TestUnknownTypeIsRejectedAndRemembered(t *testing.T) {
	w := newWorld(t)
	m := mut(1, "stock.adjust", `{}`) // no handler yet
	want(t, w.push(t, w.d, m)[0], api.Rejected, "unsupported_type")
	// A resend repeats the rejection, so a device that missed the first answer still files it for review.
	want(t, w.push(t, w.d, m)[0], api.Rejected, "unsupported_type")
	if n := w.count(t, `select count(*) from sync_receipts where mutation_id = $1 and result = 'rejected' and error_code = 'unsupported_type'`, m.ID); n != 1 {
		t.Fatalf("receipt not stored as rejected")
	}
}

func TestRejectedHandlerUndoesItsWritesButKeepsTheReceipt(t *testing.T) {
	w := newWorld(t)
	m := mut(1, "order.complete", `{"fail":"invalid"}`)
	want(t, w.push(t, w.d, m)[0], api.Rejected, "total_invalid")
	if n := w.count(t, `select count(*) from change_log where entity_id = $1`, m.ID); n != 0 {
		t.Fatalf("rejected mutation left %d changes behind", n)
	}
	want(t, w.push(t, w.d, m)[0], api.Rejected, "total_invalid")
}

func TestTemporaryFailureLeavesNothingAndCanBeRetried(t *testing.T) {
	w := newWorld(t)
	m := mut(1, "order.complete", `{"fail":"temporary"}`)
	want(t, w.push(t, w.d, m)[0], api.Retry, "temporary_error")
	if n := w.count(t, `select count(*) from sync_receipts where mutation_id = $1`, m.ID); n != 0 {
		t.Fatalf("a retry must leave no receipt, found %d", n)
	}
	m.Payload = json.RawMessage(`{}`)
	want(t, w.push(t, w.d, m)[0], api.Applied, "")
}

func TestNeedsReviewAndClockSkew(t *testing.T) {
	w := newWorld(t)
	want(t, w.push(t, w.d, mut(1, "order.complete", `{"review":true}`))[0], api.NeedsReview, "total_mismatch")

	// Made offline three hours ago and sent now, on a device with a correct clock: normal, applied.
	old := mut(2, "order.complete", `{}`)
	old.CreatedAt = base.Add(-3 * time.Hour)
	want(t, w.push(t, w.d, old)[0], api.Applied, "")
	if n := w.count(t, `select count(*) from sync_receipts where mutation_id = $1 and result = 'applied'`, old.ID); n != 1 {
		t.Fatal("an old mutation must be recorded as applied")
	}

	// 15 minutes ahead of the server clock: flagged, but still applied (the change exists).
	ahead := mut(3, "order.complete", `{}`)
	ahead.CreatedAt = base.Add(15 * time.Minute)
	want(t, w.push(t, w.d, ahead)[0], api.NeedsReview, "clock_skew")
	if n := w.count(t, `select count(*) from change_log where entity_id = $1`, ahead.ID); n != 1 {
		t.Fatalf("skewed mutation was not applied")
	}

	// Inside the tolerance (9 minutes ahead) is fine.
	ok := mut(4, "order.complete", `{}`)
	ok.CreatedAt = base.Add(9 * time.Minute)
	want(t, w.push(t, w.d, ok)[0], api.Applied, "")
}

func TestFutureToleranceComesFromConfiguration(t *testing.T) {
	w := newWorld(t)
	w.svc.SetFutureTolerance(2 * time.Minute)
	m := mut(1, "order.complete", `{}`)
	m.CreatedAt = base.Add(3 * time.Minute)
	want(t, w.push(t, w.d, m)[0], api.NeedsReview, "clock_skew")
	w.svc.SetFutureTolerance(time.Hour)
	m2 := mut(2, "order.complete", `{}`)
	m2.CreatedAt = base.Add(30 * time.Minute)
	want(t, w.push(t, w.d, m2)[0], api.Applied, "")
}

func TestReusedIdentifiersAreRejectedNotCrashed(t *testing.T) {
	w := newWorld(t)
	first := mut(1, "order.complete", `{}`)
	want(t, w.push(t, w.d, first)[0], api.Applied, "")

	// The same device_seq under a different mutation_id.
	clash := mut(1, "order.complete", `{}`)
	want(t, w.push(t, w.d, clash)[0], api.Rejected, "device_seq_reused")

	// A mutation_id another business already used.
	stolen := first
	stolen.DeviceSeq = 1
	r := w.push(t, w.other, stolen)[0]
	want(t, r, api.Rejected, "mutation_id_conflict")
	if n := w.count(t, `select count(*) from change_log where business_id = $1`, w.other.BusinessID); n != 0 {
		t.Fatalf("the other business got %d changes", n)
	}
}

func TestMalformedMutations(t *testing.T) {
	w := newWorld(t)
	noID := mut(1, "order.complete", `{}`)
	noID.ID = uuid.Nil
	want(t, w.push(t, w.d, noID)[0], api.Rejected, "invalid_mutation_id")
	zero := mut(0, "order.complete", `{}`)
	want(t, w.push(t, w.d, zero)[0], api.Rejected, "invalid_device_seq")
	noActor := mut(2, "order.complete", `{}`)
	noActor.ActorID = uuid.Nil
	want(t, w.push(t, w.d, noActor)[0], api.Rejected, "invalid_actor")
	// The identifiable one is remembered, the unusable ones are not.
	if n := w.count(t, `select count(*) from sync_receipts`); n != 1 {
		t.Fatalf("receipts = %d, want 1", n)
	}

	big := make([]api.Mutation, api.MaxBatch+1)
	_, _, err := w.svc.Push(context.Background(), w.d, big)
	if ae, ok := apperr.As(err); !ok || ae.Code() != "batch_too_large" {
		t.Fatalf("error = %v", err)
	}
}

func TestHeartbeatUpdatesTheDevice(t *testing.T) {
	w := newWorld(t)
	want(t, w.push(t, w.d, mut(1, "device.heartbeat", `{"app_version":"0.4.2","pending_mutations":7}`))[0], api.Applied, "")
	var ver string
	var pending int
	if err := w.db.Owner.QueryRow(context.Background(), `select app_version, pending_mutations from devices where id = $1`, w.d.ID).Scan(&ver, &pending); err != nil {
		t.Fatal(err)
	}
	if ver != "0.4.2" || pending != 7 {
		t.Fatalf("device = %q %d", ver, pending)
	}
	want(t, w.push(t, w.d, mut(2, "device.heartbeat", `{"pending_mutations":-1}`))[0], api.Rejected, "invalid_payload")
}

func TestPullScopesPagesAndCursor(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	otherOutlet := uuid.New()
	ins := func(biz uuid.UUID, outlet any) {
		if _, err := w.db.Owner.Exec(ctx, `insert into change_log (business_id, outlet_id, entity, entity_id, op) values ($1, $2, 'product', gen_random_uuid(), 'upsert')`, biz, outlet); err != nil {
			t.Fatal(err)
		}
	}
	ins(w.d.BusinessID, nil)         // whole business: visible
	ins(w.d.BusinessID, w.outlet)    // this outlet: visible
	ins(w.d.BusinessID, otherOutlet) // another outlet: hidden
	ins(w.other.BusinessID, nil)     // another business: hidden
	ins(w.d.BusinessID, nil)         // visible

	first, err := w.svc.Pull(ctx, w.d, 0, 2)
	if err != nil || len(first.Changes) != 2 || !first.HasMore || first.Cursor != first.Changes[1].Seq {
		t.Fatalf("first page: %+v %v", first, err)
	}
	second, err := w.svc.Pull(ctx, w.d, first.Cursor, 2)
	if err != nil || len(second.Changes) != 1 || second.HasMore || second.Cursor != second.Changes[0].Seq {
		t.Fatalf("second page: %+v %v", second, err)
	}
	empty, err := w.svc.Pull(ctx, w.d, second.Cursor, 2)
	if err != nil || len(empty.Changes) != 0 || empty.Cursor != second.Cursor || empty.HasMore {
		t.Fatalf("empty page: %+v %v", empty, err)
	}
	if _, err := w.svc.Pull(ctx, w.d, -1, 2); err == nil {
		t.Fatal("a negative cursor must be refused")
	}

	boot, err := w.svc.Bootstrap(ctx, w.d, "")
	if err != nil || boot.Cursor != second.Cursor || boot.NextToken != "" || len(boot.Entities) != 0 {
		t.Fatalf("bootstrap = %+v (%v), want cursor %d and no entities", boot, err, second.Cursor)
	}
}

func TestPushedChangesCanBePulled(t *testing.T) {
	w := newWorld(t)
	m := mut(1, "order.complete", `{}`)
	w.push(t, w.d, m)
	page, err := w.svc.Pull(context.Background(), w.d, 0, 10)
	if err != nil || len(page.Changes) != 1 || page.Changes[0].EntityID != m.ID || page.Changes[0].Entity != "order" {
		t.Fatalf("pull: %+v %v", page, err)
	}
}

func TestConcurrentResendsApplyOnce(t *testing.T) {
	w := newWorld(t)
	m := mut(1, "order.complete", `{}`)
	const n = 8
	out := make(chan api.Outcome, n)
	for i := 0; i < n; i++ {
		go func() {
			res, _, err := w.svc.Push(context.Background(), w.d, []api.Mutation{m})
			if err != nil {
				out <- api.Retry
				return
			}
			out <- res[0].Outcome
		}()
	}
	counts := map[api.Outcome]int{}
	for i := 0; i < n; i++ {
		counts[<-out]++
	}
	if counts[api.Applied] != 1 || counts[api.Duplicate] != n-1 {
		t.Fatalf("outcomes = %v, want 1 applied and %d duplicates", counts, n-1)
	}
	if c := w.count(t, `select count(*) from change_log where entity_id = $1`, m.ID); c != 1 {
		t.Fatalf("ran %d times", c)
	}
}

// A change that commits after a newer one must not be skipped by a device that pulled in between.
// Without the trigger of 0005 the second insert gets seq 4 while the first holds seq 3 and is still
// open; the pull in the middle returns 4 and the device never sees 3.
func TestPullNeverSkipsAChangeThatCommitsLate(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	const ins = `insert into change_log (business_id, outlet_id, entity, entity_id, op) values ($1, null, 'product', $2, 'upsert')`
	idA, idB := uuid.New(), uuid.New()

	txA, err := w.db.App.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer txA.Rollback(ctx) //nolint:errcheck
	if _, err := txA.Exec(ctx, `select set_config('app.business_id', $1, true)`, w.d.BusinessID.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := txA.Exec(ctx, ins, w.d.BusinessID, idA); err != nil {
		t.Fatal(err)
	}

	// B is a second writer of the same business; it must wait for A, so it runs in a goroutine.
	bDone := make(chan error, 1)
	go func() {
		txB, err := w.db.App.Begin(ctx)
		if err != nil {
			bDone <- err
			return
		}
		defer txB.Rollback(ctx) //nolint:errcheck
		if _, err := txB.Exec(ctx, `select set_config('app.business_id', $1, true)`, w.d.BusinessID.String()); err != nil {
			bDone <- err
			return
		}
		if _, err := txB.Exec(ctx, ins, w.d.BusinessID, idB); err != nil {
			bDone <- err
			return
		}
		bDone <- txB.Commit(ctx)
	}()

	select {
	case err := <-bDone:
		t.Fatalf("B finished while A was still open (err=%v): writers of one business must queue", err)
	case <-time.After(300 * time.Millisecond):
	}

	// A device pulls while A is open: it sees nothing, so its cursor stays where it was.
	mid, err := w.svc.Pull(ctx, w.d, 0, 10)
	if err != nil || len(mid.Changes) != 0 {
		t.Fatalf("pull while A is open: %+v %v", mid, err)
	}

	// A change of another business does not wait for A.
	other := make(chan error, 1)
	go func() {
		_, err := w.db.Owner.Exec(ctx, ins, w.other.BusinessID, uuid.New())
		other <- err
	}()
	select {
	case err := <-other:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a writer of another business was blocked by A")
	}

	if err := txA.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-bDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("B did not finish after A committed")
	}

	// Both arrive, in commit order, whichever way the device pulls.
	page, err := w.svc.Pull(ctx, w.d, mid.Cursor, 10)
	if err != nil || len(page.Changes) != 2 {
		t.Fatalf("pull after both: %+v %v", page, err)
	}
	if page.Changes[0].EntityID != idA || page.Changes[1].EntityID != idB || page.Changes[0].Seq >= page.Changes[1].Seq {
		t.Fatalf("changes are not in commit order: %+v (A=%s B=%s)", page.Changes, idA, idB)
	}
	again, err := w.svc.Pull(ctx, w.d, page.Cursor, 10)
	if err != nil || len(again.Changes) != 0 {
		t.Fatalf("nothing more expected: %+v %v", again, err)
	}
}

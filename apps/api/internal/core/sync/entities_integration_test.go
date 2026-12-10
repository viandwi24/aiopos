//go:build integration

package sync_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"sort"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	coresync "pos/api/internal/core/sync"
	"pos/api/internal/core/sync/api"
	"pos/api/internal/platform/tenant"
)

// memReader is a domain's Reader over an in-memory map, enough to test sync without any domain.
type memReader struct {
	rows  map[uuid.UUID]json.RawMessage
	reads int // calls to Read
}

func newMem() *memReader { return &memReader{rows: map[uuid.UUID]json.RawMessage{}} }

func (m *memReader) put(name string) uuid.UUID {
	id := uuid.New()
	m.rows[id] = json.RawMessage(fmt.Sprintf(`{"name":%q}`, name))
	return id
}

func (m *memReader) Read(_ context.Context, _ pgx.Tx, _ api.Device, ids []uuid.UUID) (map[uuid.UUID]json.RawMessage, error) {
	m.reads++
	out := map[uuid.UUID]json.RawMessage{}
	for _, id := range ids {
		if raw, ok := m.rows[id]; ok {
			out[id] = raw
		}
	}
	return out, nil
}

func (m *memReader) Snapshot(_ context.Context, _ pgx.Tx, _ api.Device, after uuid.UUID, limit int) ([]api.Item, error) {
	var items []api.Item
	for id, raw := range m.rows {
		if id.String() > after.String() {
			items = append(items, api.Item{ID: id, Data: raw})
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ID.String() < items[j].ID.String() })
	if len(items) > limit {
		items = items[:limit]
	}
	return items, nil
}

func (w *world) logChange(t *testing.T, entity string, id uuid.UUID, op string) {
	t.Helper()
	if _, err := w.db.Owner.Exec(context.Background(), `insert into change_log (business_id, outlet_id, entity, entity_id, op) values ($1, null, $2, $3, $4)`, w.d.BusinessID, entity, id, op); err != nil {
		t.Fatal(err)
	}
}

func TestPullCarriesTheCurrentData(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	products := newMem()
	w.svc.RegisterEntity("product", products)

	a, b, gone := products.put("Kopi"), products.put("Teh"), products.put("Roti")
	w.logChange(t, "product", a, "upsert")
	w.logChange(t, "product", a, "upsert") // changed twice: both entries carry the state it has now
	w.logChange(t, "product", b, "archive")
	w.logChange(t, "product", gone, "upsert")
	w.logChange(t, "order", uuid.New(), "upsert") // no Reader: passed on without data
	delete(products.rows, gone)                   // removed after it was logged
	products.rows[a] = json.RawMessage(`{"name":"Kopi Susu"}`)

	page, err := w.svc.Pull(ctx, w.d, 0, 100)
	if err != nil || len(page.Changes) != 5 {
		t.Fatalf("pull: %+v %v", page, err)
	}
	if products.reads != 1 {
		t.Fatalf("Read called %d times, want once for the whole page", products.reads)
	}
	for i, wantData := range []string{`{"name":"Kopi Susu"}`, `{"name":"Kopi Susu"}`, "", "", ""} {
		if got := string(page.Changes[i].Data); got != wantData {
			t.Errorf("change %d data = %q, want %q", i, got, wantData)
		}
	}
	ops := []string{page.Changes[0].Op, page.Changes[1].Op, page.Changes[2].Op, page.Changes[3].Op, page.Changes[4].Op}
	if want := []string{"upsert", "upsert", "archive", "archive", "upsert"}; fmt.Sprint(ops) != fmt.Sprint(want) {
		t.Fatalf("ops = %v, want %v (a vanished entity is sent as archive)", ops, want)
	}
}

func TestBootstrapPagesCoverEveryEntityOnce(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	cats, products := newMem(), newMem()
	w.svc.RegisterEntity("category", cats)
	w.svc.RegisterEntity("product", products)
	w.svc.SetBootstrapPageSize(4)
	want := map[uuid.UUID]string{}
	for i := 0; i < 3; i++ {
		want[cats.put("c")] = "category"
	}
	for i := 0; i < 6; i++ { // 9 entities in pages of 4: 4 + 4 + 1
		want[products.put("p")] = "product"
	}
	w.logChange(t, "product", uuid.New(), "upsert") // seq 1 is the cursor of the snapshot

	var seen []string
	got := map[uuid.UUID]string{}
	token, pages := "", 0
	for {
		page, err := w.svc.Bootstrap(ctx, w.d, token)
		if err != nil {
			t.Fatal(err)
		}
		pages++
		if page.Cursor == 0 {
			t.Fatalf("page %d: cursor 0", pages)
		}
		if len(page.Entities) > 4 {
			t.Fatalf("page %d has %d entities, limit 4", pages, len(page.Entities))
		}
		for _, e := range page.Entities {
			if e.Op != "upsert" || e.Seq != 0 || len(e.Data) == 0 {
				t.Fatalf("snapshot entity = %+v", e)
			}
			if _, dup := got[e.EntityID]; dup {
				t.Fatalf("entity %s sent twice", e.EntityID)
			}
			got[e.EntityID] = e.Entity
			seen = append(seen, e.Entity)
		}
		if page.NextToken == "" {
			break
		}
		token = page.NextToken
		if pages > 10 {
			t.Fatal("no end in sight")
		}
	}
	if len(got) != len(want) {
		t.Fatalf("got %d entities, want %d", len(got), len(want))
	}
	for id, e := range want {
		if got[id] != e {
			t.Errorf("entity %s: got %q, want %q", id, got[id], e)
		}
	}
	// Categories come first: a product's category is on the device before the product is.
	for i, e := range seen {
		if e == "product" && i < 3 {
			t.Fatalf("a product came before the categories: %v", seen)
		}
	}
	if pages != 3 {
		t.Fatalf("pages = %d, want 3", pages)
	}
}

func TestBootstrapCursorIsTakenBeforeTheSnapshot(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	products := newMem()
	w.svc.RegisterEntity("product", products)
	w.svc.SetBootstrapPageSize(2)
	for i := 0; i < 3; i++ {
		products.put("p")
	}
	w.logChange(t, "product", uuid.New(), "upsert")
	first, err := w.svc.Bootstrap(ctx, w.d, "")
	if err != nil || first.NextToken == "" {
		t.Fatalf("first: %+v %v", first, err)
	}
	// A change after the snapshot started does not move the cursor of the pages that follow:
	// the pull that comes after the download brings it.
	w.logChange(t, "product", uuid.New(), "upsert")
	second, err := w.svc.Bootstrap(ctx, w.d, first.NextToken)
	if err != nil || second.Cursor != first.Cursor || second.NextToken != "" {
		t.Fatalf("second: %+v %v (first cursor %d)", second, err, first.Cursor)
	}
	pull, err := w.svc.Pull(ctx, w.d, second.Cursor, 10)
	if err != nil || len(pull.Changes) != 1 {
		t.Fatalf("pull after the snapshot: %+v %v", pull, err)
	}
}

func TestBootstrapRefusesABadToken(t *testing.T) {
	w := newWorld(t)
	w.svc.RegisterEntity("product", newMem())
	unknown := base64.RawURLEncoding.EncodeToString([]byte(`{"c":1,"e":"gone","a":"00000000-0000-0000-0000-000000000000"}`))
	for _, tok := range []string{"nonsense", unknown, "eyJjIjotMSwiZSI6MCwiYSI6IjAwMDAwMDAwLTAwMDAtMDAwMC0wMDAwLTAwMDAwMDAwMDAwMCJ9", "eyJjIjoxLCJlIjo5LCJhIjoiMDAwMDAwMDAtMDAwMC0wMDAwLTAwMDAtMDAwMDAwMDAwMDAwIn0"} {
		_, err := w.svc.Bootstrap(context.Background(), w.d, tok)
		if err == nil {
			t.Errorf("token %q was accepted", tok)
		}
	}
}

// A deploy may register one more entity while a device is downloading. The token holds the name of
// the entity being sent, so the download goes on where it was and skips nothing it had not sent.
func TestBootstrapTokenSurvivesANewEntityInFront(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	cats, products := newMem(), newMem()
	w.svc.RegisterEntity("category", cats)
	w.svc.RegisterEntity("product", products)
	w.svc.SetBootstrapPageSize(4)
	want := map[uuid.UUID]bool{}
	for i := 0; i < 2; i++ {
		want[cats.put("c")] = true
	}
	for i := 0; i < 5; i++ {
		want[products.put("p")] = true
	}
	first, err := w.svc.Bootstrap(ctx, w.d, "")
	if err != nil || first.NextToken == "" {
		t.Fatalf("first page: %v %q", err, first.NextToken)
	}
	got := map[uuid.UUID]bool{}
	for _, e := range first.Entities {
		got[e.EntityID] = true
	}

	// The new build serves "brand" before the others; the old token is presented to it.
	next := coresync.New(tenant.New(w.db.App), nil)
	next.RegisterEntity("brand", newMem())
	next.RegisterEntity("category", cats)
	next.RegisterEntity("product", products)
	next.SetBootstrapPageSize(4)
	token := first.NextToken
	for pages := 0; token != ""; pages++ {
		if pages > 10 {
			t.Fatal("no end in sight")
		}
		page, err := next.Bootstrap(ctx, w.d, token)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range page.Entities {
			if got[e.EntityID] {
				t.Fatalf("entity %s sent twice", e.EntityID)
			}
			got[e.EntityID] = true
		}
		token = page.NextToken
	}
	for id := range want {
		if !got[id] {
			t.Errorf("entity %s was skipped", id)
		}
	}
}

//go:build integration

package main

// fnb.kitchen end to end over real Postgres: a sale pushed by a tablet, the outbox dispatcher, the
// module's subscribers, the status mutations a kitchen screen pushes and what a device pulls back.

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/platform"
	platformapi "pos/api/internal/core/platform/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/modules/kitchen"
	"pos/api/internal/modules/kitchen/api"
	"pos/api/internal/platform/events"
	"pos/api/internal/platform/tenant"
)

type kitchenRig struct {
	*salesWorld
	found         *foundation
	svc           *kitchen.Service
	food          uuid.UUID // categories of shop a
	drink         uuid.UUID
	foodB, drinkB uuid.UUID // categories of shop b
}

func newKitchenRig(t *testing.T) *kitchenRig {
	t.Helper()
	w := newBareSalesWorld(t)
	run := tenant.New(w.d.App)
	found, err := newFoundation(run, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	registerKitchenSync(w.svc, found.Modules)
	r := &kitchenRig{salesWorld: w, found: found, food: uuid.New(), drink: uuid.New(), foodB: uuid.New(), drinkB: uuid.New(),
		svc: kitchen.NewService(run, found.Modules, platform.Business{}, time.Now)}
	w.exec(t, w.a.biz, `insert into categories (id, business_id, name) values ($1, $3, 'Makanan'), ($2, $3, 'Minuman')`, r.food, r.drink, w.a.biz)
	w.exec(t, w.b.biz, `insert into categories (id, business_id, name) values ($1, $3, 'Makanan'), ($2, $3, 'Minuman')`, r.foodB, r.drinkB, w.b.biz)
	return r
}

func (r *kitchenRig) enable(t *testing.T, biz uuid.UUID) {
	t.Helper()
	if _, err := r.found.Modules.Enable(context.Background(), biz, api.Key, platformapi.Actor{}); err != nil {
		t.Fatal(err)
	}
}

func (r *kitchenRig) dispatch(t *testing.T, sh ...tenantShop) {
	t.Helper()
	ids := make([]uuid.UUID, 0, len(sh))
	for _, s := range sh {
		ids = append(ids, s.biz)
	}
	settle(t, r.found, r.d.Owner, ids...)
}

// kitchenSale is the usual sale with the coffee line in drinks and the tea line in food.
func (r *kitchenRig) kitchenSale(sh tenantShop) *sale {
	s := sh.sale()
	drink, food := r.drink, r.food
	if sh.biz == r.b.biz {
		drink, food = r.drinkB, r.foodB
	}
	s.lines[0]["category_id"] = drink
	s.lines[1]["category_id"] = food
	return s
}

func (r *kitchenRig) station(t *testing.T, biz uuid.UUID, name string, cats ...uuid.UUID) api.Station {
	t.Helper()
	st, err := r.svc.CreateStation(context.Background(), biz, api.StationInput{ID: uuid.New(), Name: &name, CategoryIDs: &cats})
	if err != nil {
		t.Fatalf("create station %s: %v", name, err)
	}
	return st
}

func (r *kitchenRig) pushKitchen(t *testing.T, sh tenantShop, typ string, id uuid.UUID, payload any) syncapi.Result {
	t.Helper()
	raw, _ := json.Marshal(payload)
	r.seq++
	m := syncapi.Mutation{ID: id, DeviceSeq: r.seq, Type: typ, CreatedAt: time.Now().Add(-time.Second), ActorID: sh.cashier, Payload: raw}
	res, _, err := r.salesWorld.svc.Push(context.Background(), sh.dev(), []syncapi.Mutation{m})
	if err != nil || len(res) != 1 {
		t.Fatalf("push %s: %v %v", typ, res, err)
	}
	return res[0]
}

type ticketRow struct {
	ID      uuid.UUID
	Station string
	Status  string
	Lines   int
	Resend  bool
}

func (r *kitchenRig) tickets(t *testing.T, biz, order uuid.UUID) []ticketRow {
	t.Helper()
	ctx := context.Background()
	var out []ticketRow
	err := tenant.New(r.d.App).ReadTx(ctx, biz, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select t.id, s.name, t.status, (select count(*) from fnb_kitchen_ticket_lines l where l.ticket_id = t.id), t.resend
			from fnb_kitchen_tickets t join fnb_kitchen_stations s on s.id = t.station_id and s.business_id = t.business_id
			where t.order_id = $1 order by s.name, t.created_at, t.id`, order)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var tr ticketRow
			if err := rows.Scan(&tr.ID, &tr.Station, &tr.Status, &tr.Lines, &tr.Resend); err != nil {
				return err
			}
			out = append(out, tr)
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func (r *kitchenRig) events(t *testing.T, biz uuid.UUID, typ string) int {
	t.Helper()
	return r.count(t, biz, `select count(*) from outbox_events where type = $1`, typ)
}

func TestKitchenMakesOneTicketPerStation(t *testing.T) {
	r := newKitchenRig(t)
	r.enable(t, r.a.biz)
	r.station(t, r.a.biz, "Dapur")               // first station: takes what nobody mapped
	bar := r.station(t, r.a.biz, "Bar", r.drink) // drinks go to the bar

	s := r.kitchenSale(r.a)
	want(t, r.push(t, r.a, r.a.cashier, s), syncapi.Applied, "")
	r.dispatch(t, r.a)

	got := r.tickets(t, r.a.biz, s.id())
	if len(got) != 2 || got[0].Station != "Bar" || got[0].Lines != 1 || got[1].Station != "Dapur" || got[1].Lines != 1 {
		t.Fatalf("tickets: %+v", got)
	}
	if n := r.events(t, r.a.biz, api.EventSentToKitchen); n != 2 {
		t.Errorf("%d order.sent_to_kitchen events, want 2", n)
	}

	// Delivered again, or sent again by the tablet: nothing is added twice.
	r.dispatch(t, r.a)
	want(t, r.push(t, r.a, r.a.cashier, s), syncapi.Applied, "")
	r.dispatch(t, r.a)
	if again := r.tickets(t, r.a.biz, s.id()); len(again) != 2 {
		t.Fatalf("after a second delivery: %+v", again)
	}

	// A line added to the bill later gets a ticket of its own, with that line only.
	extra := uuid.New()
	r.exec(t, r.a.biz, `insert into order_lines (id, business_id, order_id, variant_id, product_name, variant_name, category_id, qty, unit_price, gross, net, created_by, created_at)
		values ($1, $2, $3, $4, 'Es teh', '', $5, 1, 5000, 5000, 5000, $6, now())`, extra, r.a.biz, s.id(), r.a.tea, r.drink, r.a.cashier)
	ev, err := events.New("order.lines_changed", r.a.biz, map[string]any{"order_id": s.id(), "added_line_ids": []uuid.UUID{extra}})
	if err != nil {
		t.Fatal(err)
	}
	ev.OutletID = uuid.NullUUID{UUID: r.a.outlet, Valid: true}
	if err := tenant.New(r.d.App).Tx(context.Background(), r.a.biz, func(ctx context.Context, tx pgx.Tx) error { return events.Publish(ctx, tx, ev) }); err != nil {
		t.Fatal(err)
	}
	r.dispatch(t, r.a)
	got = r.tickets(t, r.a.biz, s.id())
	if len(got) != 3 || got[0].Station != "Bar" || got[1].Station != "Bar" || got[0].Lines+got[1].Lines != 2 {
		t.Fatalf("after a line was added: %+v", got)
	}

	// The kitchen marks the first bar ticket: ready twice is one change, done can not go back to ready.
	tk := got[0].ID
	want(t, r.pushKitchen(t, r.a, api.MutationTicketStatus, uuid.New(), map[string]any{"ticket_id": tk, "status": "ready"}), syncapi.Applied, "")
	want(t, r.pushKitchen(t, r.a, api.MutationTicketStatus, uuid.New(), map[string]any{"ticket_id": tk, "status": "ready"}), syncapi.Applied, "")
	r.dispatch(t, r.a)
	if n := r.events(t, r.a.biz, api.EventLineReady); n != 1 {
		t.Errorf("%d order.line_ready events, want 1", n)
	}
	want(t, r.pushKitchen(t, r.a, api.MutationTicketStatus, uuid.New(), map[string]any{"ticket_id": tk, "status": "done"}), syncapi.Applied, "")
	want(t, r.pushKitchen(t, r.a, api.MutationTicketStatus, uuid.New(), map[string]any{"ticket_id": tk, "status": "ready"}), syncapi.Applied, "")
	if st := r.tickets(t, r.a.biz, s.id())[0].Status; st != "done" {
		t.Errorf("a late ready moved a done ticket to %s", st)
	}
	want(t, r.pushKitchen(t, r.a, api.MutationTicketStatus, uuid.New(), map[string]any{"ticket_id": uuid.New(), "status": "ready"}), syncapi.Rejected, api.RejectUnknownTicket)
	want(t, r.pushKitchen(t, r.a, api.MutationTicketStatus, uuid.New(), map[string]any{"ticket_id": tk, "status": "gone"}), syncapi.Rejected, api.RejectInvalidPayload)

	// What a device pulls: live tickets only (done leaves as archive), and the stations.
	reader := kitchen.TicketReader()
	var live map[uuid.UUID]json.RawMessage
	err = tenant.New(r.d.App).ReadTx(context.Background(), r.a.biz, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		live, err = reader.Read(ctx, tx, r.a.dev(), []uuid.UUID{got[0].ID, got[1].ID, got[2].ID})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := live[tk]; ok || len(live) != 2 {
		t.Errorf("pulled %d live tickets, done one among them: %v", len(live), ok)
	}
	var snap []syncapi.Item
	err = tenant.New(r.d.App).ReadTx(context.Background(), r.a.biz, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		snap, err = kitchen.StationReader().Snapshot(ctx, tx, r.a.dev(), uuid.Nil, 50)
		return err
	})
	if err != nil || len(snap) != 2 {
		t.Fatalf("station snapshot: %d %v", len(snap), err)
	}
	if n := r.count(t, r.a.biz, `select count(*) from change_log where entity = 'fnb_kitchen_ticket' and op = 'archive'`); n == 0 {
		t.Error("a done ticket left no archive in change_log")
	}
	_ = bar
}

func TestKitchenResendAndVoid(t *testing.T) {
	r := newKitchenRig(t)
	r.enable(t, r.a.biz)
	r.station(t, r.a.biz, "Dapur")
	s := r.kitchenSale(r.a)
	want(t, r.push(t, r.a, r.a.cashier, s), syncapi.Applied, "")
	r.dispatch(t, r.a)

	line := s.lines[0]["id"].(uuid.UUID)
	tid := uuid.New()
	want(t, r.pushKitchen(t, r.a, api.MutationResend, uuid.New(), map[string]any{"ticket_id": tid, "order_line_id": line}), syncapi.Applied, "")
	want(t, r.pushKitchen(t, r.a, api.MutationResend, uuid.New(), map[string]any{"ticket_id": tid, "order_line_id": line}), syncapi.Applied, "") // same ticket id: once
	want(t, r.pushKitchen(t, r.a, api.MutationResend, uuid.New(), map[string]any{"ticket_id": uuid.New(), "order_line_id": uuid.New()}), syncapi.Rejected, api.RejectUnknownLine)
	got := r.tickets(t, r.a.biz, s.id())
	if len(got) != 2 || !got[1].Resend && !got[0].Resend {
		t.Fatalf("after a resend: %+v", got)
	}

	ev, err := events.New("order.voided", r.a.biz, map[string]any{"order_id": s.id()})
	if err != nil {
		t.Fatal(err)
	}
	if err := tenant.New(r.d.App).Tx(context.Background(), r.a.biz, func(ctx context.Context, tx pgx.Tx) error { return events.Publish(ctx, tx, ev) }); err != nil {
		t.Fatal(err)
	}
	r.dispatch(t, r.a)
	for _, tr := range r.tickets(t, r.a.biz, s.id()) {
		if tr.Status != "cancelled" {
			t.Errorf("ticket %s is %s after the order was voided", tr.ID, tr.Status)
		}
	}
}

// Nothing to set up: the first ticket makes the station "Dapur". A business with the module off gets none.
func TestKitchenNeedsNoSetupAndStaysOffWhenOff(t *testing.T) {
	r := newKitchenRig(t)
	r.enable(t, r.a.biz) // b stays off
	sa, sb := r.kitchenSale(r.a), r.kitchenSale(r.b)
	want(t, r.push(t, r.a, r.a.cashier, sa), syncapi.Applied, "")
	want(t, r.push(t, r.b, r.b.cashier, sb), syncapi.Applied, "")
	r.dispatch(t, r.a, r.b)

	got := r.tickets(t, r.a.biz, sa.id())
	if len(got) != 1 || got[0].Station != "Dapur" || got[0].Lines != 2 {
		t.Fatalf("no setup: %+v", got)
	}
	if n := r.count(t, r.b.biz, `select count(*) from fnb_kitchen_tickets where business_id = $1`, r.b.biz) + r.count(t, r.b.biz, `select count(*) from fnb_kitchen_stations where business_id = $1`, r.b.biz); n != 0 {
		t.Errorf("module off, yet %d kitchen rows", n)
	}
	// A kitchen mutation of a business with the module off is refused.
	want(t, r.pushKitchen(t, r.b, api.MutationTicketStatus, uuid.New(), map[string]any{"ticket_id": got[0].ID, "status": "ready"}), syncapi.Rejected, api.RejectNotActive)
	if _, err := r.svc.Stations(context.Background(), r.b.biz); err == nil {
		t.Error("stations of a business with the module off were served")
	}

	// Isolation as pos_app: the other business sees none of a's tickets.
	err := tenant.New(r.d.App).ReadTx(context.Background(), r.b.biz, func(ctx context.Context, tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `select count(*) from fnb_kitchen_tickets where business_id = $1`, r.a.biz).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			t.Errorf("business b read %d tickets of business a", n)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestKitchenStationRules(t *testing.T) {
	r := newKitchenRig(t)
	r.enable(t, r.a.biz)
	ctx := context.Background()
	dapur := r.station(t, r.a.biz, "Dapur", r.food)
	if !dapur.IsDefault {
		t.Fatal("the first station is not the default")
	}
	name := "dapur"
	if _, err := r.svc.CreateStation(ctx, r.a.biz, api.StationInput{ID: uuid.New(), Name: &name}); err == nil {
		t.Error("a station name was used twice")
	}
	bar := r.station(t, r.a.biz, "Bar", r.food) // takes food from the kitchen
	if st, _ := r.svc.Stations(ctx, r.a.biz); len(st) != 2 || len(st[0].CategoryIDs) != 0 || len(st[1].CategoryIDs) != 1 {
		t.Fatalf("food did not move: %+v", st)
	}
	bad := []uuid.UUID{uuid.New()}
	if _, err := r.svc.UpdateStation(ctx, r.a.biz, bar.ID, api.StationInput{CategoryIDs: &bad}); err == nil {
		t.Error("an unknown category was mapped")
	}
	yes := true
	if _, err := r.svc.UpdateStation(ctx, r.a.biz, dapur.ID, api.StationInput{Archived: &yes}); err != nil {
		t.Fatal(err)
	}
	st, _ := r.svc.Stations(ctx, r.a.biz)
	if len(st) != 1 || !st[0].IsDefault || st[0].ID != bar.ID {
		t.Fatalf("after archiving the default: %+v", st)
	}
	if _, err := r.svc.UpdateStation(ctx, r.a.biz, bar.ID, api.StationInput{Archived: &yes}); err == nil {
		t.Error("the last station was archived")
	}
	sum, err := r.svc.Summary(ctx, r.a.biz, "", nil)
	if err != nil || sum.Tickets != 0 {
		t.Errorf("summary: %+v %v", sum, err)
	}
}

// A tablet works the tickets and orders of its own outlet only; another outlet's are unknown to it.
func TestKitchenMutationsStayInTheDevicesOutlet(t *testing.T) {
	r := newKitchenRig(t)
	r.enable(t, r.a.biz)
	r.station(t, r.a.biz, "Dapur")
	s := r.kitchenSale(r.a)
	want(t, r.push(t, r.a, r.a.cashier, s), syncapi.Applied, "")
	r.dispatch(t, r.a)
	got := r.tickets(t, r.a.biz, s.id())
	if len(got) == 0 {
		t.Fatal("no ticket")
	}
	// The ticket and the order now belong to another outlet of the business.
	other := uuid.New()
	r.exec(t, r.a.biz, `insert into outlets (id, business_id, code, name) values ($1, $2, 'ZZ', 'Cabang')`, other, r.a.biz)
	r.exec(t, r.a.biz, `update fnb_kitchen_tickets set outlet_id = $2 where order_id = $1`, s.id(), other)
	want(t, r.pushKitchen(t, r.a, api.MutationTicketStatus, uuid.New(), map[string]any{"ticket_id": got[0].ID, "status": "ready"}), syncapi.Rejected, api.RejectUnknownTicket)
	r.exec(t, r.a.biz, `update orders set outlet_id = $2 where id = $1`, s.id(), other)
	want(t, r.pushKitchen(t, r.a, api.MutationResend, uuid.New(), map[string]any{"ticket_id": uuid.New(), "order_line_id": s.lines[0]["id"]}), syncapi.Rejected, api.RejectUnknownLine)
}

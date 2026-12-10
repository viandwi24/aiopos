// Package dailytally is the module insights.daily_tally (issue #42): how many sales and how much
// revenue each outlet made in each hour. It is the first real module and the proof of the module
// rules (module-system.md): its own table, a subscriber to a core event, no change to the core.
//
// v1 counts order.paid only. order.voided and refund.created are not published by the server yet,
// so the numbers are gross and the API says so (Day.GrossOnly). Nothing is recounted when the module
// is switched on again: sales made while it was off are missing (Day.CountSince tells from when).
package dailytally

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"pos/api/internal/modules/dailytally/api"
	"pos/api/internal/modules/dailytally/store"
	"pos/api/internal/platform/events"
	"pos/api/internal/platform/modules"
)

// EventOrderPaid is the core event this module counts (events.md section 3).
const EventOrderPaid = "order.paid"

// Module is what main registers (cmd/api/modules.go).
func Module() modules.Module {
	return modules.Module{
		Manifest: modules.Manifest{
			Key:        api.Key,
			Name:       "Ringkasan harian",
			Version:    1,
			Subscribes: []string{EventOrderPaid},
			UISlots:    map[string]string{"owner.home_cards": "DailyTallyCard"},
		},
		Subscriptions: []modules.Subscription{{Name: "tally", Types: []string{EventOrderPaid}, Handle: handlePaid}},
	}
}

// handlePaid adds one sale to its hour. It is idempotent because the dispatcher commits it together
// with the delivery row. The hour comes from the event's occurred_at, which is the time the sale was
// closed on the tablet: a sale made offline lands in the hour it was made, not the hour it arrived.
func handlePaid(ctx context.Context, tx pgx.Tx, ev events.Event) error {
	var p struct {
		Total *int64 `json:"total"`
	}
	if err := json.Unmarshal(ev.Payload, &p); err != nil || p.Total == nil {
		return fmt.Errorf("%s %s: payload tanpa total", ev.Type, ev.ID)
	}
	if !ev.OutletID.Valid {
		return errors.New(ev.Type + " " + ev.ID.String() + ": kejadian tanpa outlet")
	}
	return store.New(tx).AddPaidOrder(ctx, store.AddPaidOrderParams{
		BusinessID: ev.BusinessID, OutletID: ev.OutletID.UUID, HourStart: hourStart(ev.OccurredAt), Revenue: *p.Total,
	})
}

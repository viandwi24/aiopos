package fnbtables

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/modules/fnbtables/store"
	"pos/api/internal/platform/events"
)

// handleClosed frees the tables of a bill that was paid, voided or split. A split hands the tables to
// every child bill (the guests are still seated). It is idempotent: the dispatcher commits it with its
// delivery row, and a second run finds no live link.
func handleClosed(ctx context.Context, tx pgx.Tx, ev events.Event) error {
	var p struct {
		OrderID  uuid.UUID   `json:"order_id"`
		Children []uuid.UUID `json:"child_order_ids"`
	}
	if err := json.Unmarshal(ev.Payload, &p); err != nil || p.OrderID == uuid.Nil {
		return fmt.Errorf("%s %s: payload tanpa order_id", ev.Type, ev.ID)
	}
	reason := "paid"
	switch ev.Type {
	case EventVoided:
		reason = "voided"
	case EventSplit:
		reason = "split"
	}
	q := store.New(tx)
	live, err := q.LiveLinksOfOrder(ctx, store.LiveLinksOfOrderParams{BusinessID: ev.BusinessID, OrderID: p.OrderID})
	if err != nil {
		return err
	}
	if len(live) == 0 {
		return nil
	}
	if _, err := q.ReleaseOrderLinks(ctx, store.ReleaseOrderLinksParams{BusinessID: ev.BusinessID, OrderID: p.OrderID, Reason: text(reason)}); err != nil {
		return err
	}
	ids := make([]uuid.UUID, 0, len(live))
	for _, l := range live {
		ids = append(ids, l.TableID)
		if ev.Type != EventSplit {
			continue
		}
		for _, child := range p.Children {
			id, err := uuid.NewV7()
			if err != nil {
				return err
			}
			if _, err := q.InsertLink(ctx, store.InsertLinkParams{
				ID: id, BusinessID: ev.BusinessID, OrderID: child, TableID: l.TableID, Role: l.Role,
			}); err != nil {
				return fmt.Errorf("link child %s: %w", child, err)
			}
		}
	}
	if err := touch(ctx, tx, ev.BusinessID, ev.ActorID, ev.DeviceID, ids...); err != nil {
		return err
	}
	return announce(ctx, tx, ev.BusinessID, ev.ActorID, ev.DeviceID, ids...)
}

package fnbtables

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/modules/fnbtables/api"
	"pos/api/internal/modules/fnbtables/store"
	"pos/api/internal/platform/events"
)

func text(s string) pgtype.Text { return pgtype.Text{String: s, Valid: true} }

func nullUUID(id uuid.UUID) uuid.NullUUID { return uuid.NullUUID{UUID: id, Valid: id != uuid.Nil} }

// touch tells devices that tables changed (change_log, so the next pull re-reads them) and announces
// the new status. It runs in the transaction of the change itself.
func touch(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, actor, device uuid.NullUUID, tableIDs ...uuid.UUID) error {
	q := store.New(tx)
	seen := map[uuid.UUID]bool{}
	for _, id := range tableIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		t, err := q.GetTable(ctx, store.GetTableParams{BusinessID: businessID, ID: id})
		if err != nil {
			return fmt.Errorf("table %s: %w", id, err)
		}
		op := "upsert"
		if t.ArchivedAt != nil {
			op = "archive"
		}
		if err := q.InsertChangeLog(ctx, store.InsertChangeLogParams{
			BusinessID: businessID, OutletID: nullUUID(t.OutletID), Entity: api.EntityTable, EntityID: id, Op: op,
		}); err != nil {
			return fmt.Errorf("change log: %w", err)
		}
	}
	return nil
}

// announce publishes table.status_changed for each table with its status after the change.
func announce(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, actor, device uuid.NullUUID, tableIDs ...uuid.UUID) error {
	q := store.New(tx)
	seen := map[uuid.UUID]bool{}
	for _, id := range tableIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		t, err := q.GetTable(ctx, store.GetTableParams{BusinessID: businessID, ID: id})
		if err != nil {
			return fmt.Errorf("table %s: %w", id, err)
		}
		n, err := q.CountLiveBillsOfTable(ctx, store.CountLiveBillsOfTableParams{BusinessID: businessID, TableID: id})
		if err != nil {
			return err
		}
		status := api.StatusFree
		if n > 0 {
			status = api.StatusOccupied
		}
		ev, err := events.New(EventChanged, businessID, map[string]any{"table_id": id, "status": status, "bills": n})
		if err != nil {
			return err
		}
		ev.OutletID, ev.ActorID, ev.DeviceID = nullUUID(t.OutletID), actor, device
		if err := events.Publish(ctx, tx, ev); err != nil {
			return err
		}
	}
	return nil
}

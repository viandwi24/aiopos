package fnbqrorder

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/modules/fnbqrorder/api"
	"pos/api/internal/modules/fnbqrorder/store"
	"pos/api/internal/platform/events"
)

// EventTableChanged is the event of the table module (fnb.tables, events.md section 4) the module reacts to.
const EventTableChanged = "table.status_changed"

// handleTableChanged gives a table a fresh QR token when a new bill starts at it and the old token has outlived its
// lifetime (token_ttl_hours, PAR-11): the next guests scan a new QR, never one that sat on the table since yesterday.
// It does nothing while the lifetime is unlimited, while the token is alive, or when the table has more than the one
// bill that just started. Idempotent: a second delivery finds a token that is no longer expired.
func handleTableChanged(ctx context.Context, tx pgx.Tx, ev events.Event) error {
	var p struct {
		TableID uuid.UUID `json:"table_id"`
		Status  string    `json:"status"`
		Bills   int       `json:"bills"`
	}
	if err := json.Unmarshal(ev.Payload, &p); err != nil || p.TableID == uuid.Nil {
		return fmt.Errorf("%s %s: payload tanpa table_id", ev.Type, ev.ID)
	}
	if p.Status != "occupied" || p.Bills != 1 {
		return nil
	}
	q := store.New(tx)
	cfg, err := q.GetQrSettings(ctx, ev.BusinessID)
	if err != nil {
		return err
	}
	if cfg.TokenTtlHours == 0 {
		return nil
	}
	row, err := q.GetQrTable(ctx, store.GetQrTableParams{BusinessID: ev.BusinessID, TableID: p.TableID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // the table never had a QR
	}
	if err != nil {
		return err
	}
	if !ttlExpired(int(cfg.TokenTtlHours), row.RotatedAt, time.Now()) {
		return nil
	}
	// A guest who is paying (or has paid and waits for the till) still reads the status through the old token: keep it.
	busy, err := q.CountPayInFlightOfTable(ctx, store.CountPayInFlightOfTableParams{BusinessID: ev.BusinessID, TableID: nullUUID(p.TableID), Since: time.Now().Add(-api.PendingWindow)})
	if err != nil {
		return err
	}
	if busy > 0 {
		return nil
	}
	token, err := NewToken()
	if err != nil {
		return err
	}
	_, err = q.RotateQrTable(ctx, store.RotateQrTableParams{BusinessID: ev.BusinessID, TableID: p.TableID, Token: token})
	return err
}

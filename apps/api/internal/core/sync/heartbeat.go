package sync

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/sync/api"
	"pos/api/internal/platform/apperr"
)

// heartbeat handles device.heartbeat: app version and how many mutations wait in the outbox.
func heartbeat(ctx context.Context, tx pgx.Tx, d api.Device, m api.Mutation) (api.Verdict, error) {
	var p struct {
		AppVersion       string `json:"app_version"`
		PendingMutations int    `json:"pending_mutations"`
	}
	if err := json.Unmarshal(m.Payload, &p); err != nil || p.PendingMutations < 0 {
		return api.Verdict{}, apperr.New(apperr.KindUnprocessable, "invalid_payload", "Isi heartbeat tidak valid")
	}
	if len(p.AppVersion) > 40 {
		return api.Verdict{}, apperr.New(apperr.KindUnprocessable, "invalid_payload", "Versi aplikasi terlalu panjang")
	}
	_, err := tx.Exec(ctx, `
		update devices
		set app_version = nullif($3, ''), pending_mutations = $4, last_seen_at = now()
		where business_id = $1 and id = $2`, d.BusinessID, d.ID, p.AppVersion, p.PendingMutations)
	return api.Verdict{}, err
}

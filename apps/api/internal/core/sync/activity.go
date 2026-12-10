package sync

import (
	"context"

	"github.com/jackc/pgx/v5"
	"pos/api/internal/core/sync/api"
)

// What a device did, for devices.last_push_at / last_pull_at (issue #128): the admin marks a tablet
// that has not synced for days, because an iPad nobody opens can lose its local data.
type touchKind int

const (
	touchPush touchKind = iota
	touchPull           // a pull or a bootstrap
)

// touch records that an active device pushed or pulled, at most once a minute per column. A
// revoked device is not alive for this purpose (like its last_seen_at). It is best effort: a
// failure here must never refuse a sale or a pull, so the error is only logged.
func (s *Service) touch(ctx context.Context, d api.Device, k touchKind) {
	if d.Revoked {
		return
	}
	q := `update devices set last_pull_at = $3::timestamptz
		where business_id = $1 and id = $2 and (last_pull_at is null or last_pull_at < $3::timestamptz - interval '1 minute')`
	if k == touchPush {
		q = `update devices set last_push_at = $3::timestamptz
		where business_id = $1 and id = $2 and (last_push_at is null or last_push_at < $3::timestamptz - interval '1 minute')`
	}
	err := s.run.Tx(ctx, d.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, q, d.BusinessID, d.ID, s.now())
		return err
	})
	if err != nil && ctx.Err() == nil {
		s.log.Warn("device activity not recorded", "device_id", d.ID, "err", err)
	}
}

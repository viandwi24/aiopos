package storefront

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/modules/storefront/api"
	"pos/api/internal/modules/storefront/store"
)

// RetentionJob and RetentionEvery name the job that blanks the personal data of buyers (docs/PROJECT.md: assumed 90 days
// after the order ended). It runs whether or not the module is on: switching a module off keeps no one's data longer.
const (
	RetentionJob   = "storefront.anonymize"
	RetentionEvery = 6 * time.Hour
)

// Anonymize blanks the recipient, phone, address and city of every buyer whose order ended more than api.RetentionAfter
// ago, and returns how many rows changed.
func (s *Service) Anonymize(ctx context.Context, log *slog.Logger) (int, error) {
	var ids []uuid.UUID
	if err := s.run.ScanBusinessesTx(ctx, func(ctx context.Context, tx pgx.Tx) (err error) {
		ids, err = store.New(tx).ScanBusinessIDs(ctx)
		return err
	}); err != nil {
		return 0, fmt.Errorf("list businesses: %w", err)
	}
	total := 0
	before := s.now().Add(-api.RetentionAfter)
	for _, biz := range ids {
		err := s.run.Tx(ctx, biz, func(ctx context.Context, tx pgx.Tx) error {
			rows, err := store.New(tx).AnonymizeDue(ctx, store.AnonymizeDueParams{BusinessID: biz, Before: before})
			total += len(rows)
			return err
		})
		if err != nil {
			log.Error("storefront anonymize failed", "business_id", biz, "err", err)
		}
	}
	return total, nil
}

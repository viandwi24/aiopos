package bundles

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	stockapi "pos/api/internal/core/stock/api"
	"pos/api/internal/modules/bundles/store"
)

// ComponentsAt implements stockapi.BundleComponentsFunc: the components of each bundle product among productIDs as the bundle was at
// `at`, the same version rule as a sale's copy (copyComponents): the version valid at `at`, else the first one, else (rows
// written without a version) the contents now. A product that is no bundle, or a bundle removed by then, has no entry.
// Reads only, in the caller's transaction.
func ComponentsAt(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, productIDs []uuid.UUID, at time.Time) (map[uuid.UUID][]stockapi.BundleComponent, error) {
	q := store.New(tx)
	out := map[uuid.UUID][]stockapi.BundleComponent{}
	for _, pid := range productIDs {
		type item struct {
			variant uuid.UUID
			qty     int32
		}
		var items []item
		ver, err := q.VersionAt(ctx, store.VersionAtParams{BusinessID: businessID, ProductID: pid, At: at})
		if errors.Is(err, pgx.ErrNoRows) {
			first, ferr := q.FirstVersion(ctx, store.FirstVersionParams{BusinessID: businessID, ProductID: pid})
			if ferr == nil {
				ver.ID, ver.Removed, err = first.ID, first.Removed, nil
			} else {
				err = ferr
			}
		}
		switch {
		case err == nil:
			if ver.Removed {
				continue
			}
			rows, err := q.ItemsOfVersionWithCost(ctx, store.ItemsOfVersionWithCostParams{BusinessID: businessID, VersionID: ver.ID})
			if err != nil {
				return nil, fmt.Errorf("bundles: items of version %s: %w", ver.ID, err)
			}
			for _, r := range rows {
				items = append(items, item{r.ComponentVariantID, r.Qty})
			}
		case errors.Is(err, pgx.ErrNoRows):
			rows, err := q.CurrentItemsWithCost(ctx, store.CurrentItemsWithCostParams{BusinessID: businessID, ProductID: pid})
			if err != nil {
				return nil, fmt.Errorf("bundles: components of product %s: %w", pid, err)
			}
			for _, r := range rows {
				items = append(items, item{r.ComponentVariantID, r.Qty})
			}
		default:
			return nil, fmt.Errorf("bundles: version of product %s: %w", pid, err)
		}
		for _, it := range items {
			out[pid] = append(out[pid], stockapi.BundleComponent{VariantID: it.variant, Qty: it.qty})
		}
	}
	return out, nil
}

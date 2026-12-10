package devices

import (
	"context"

	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/devices/api"
	"pos/api/internal/core/devices/store"
)

// ListOutlets implements api.OutletService. A manager limited to some outlets sees only those, by
// the same OutletScope CreatePairingCode checks, so the screen never offers an outlet the server
// would refuse.
func (s *Service) ListOutlets(ctx context.Context, includeArchived bool) ([]api.Outlet, error) {
	p, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	out := []api.Outlet{}
	err = s.runner.ReadTx(ctx, p.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := store.New(tx).ListOutletsInScope(ctx, store.ListOutletsInScopeParams{
			BusinessID: p.BusinessID, OutletIds: p.Scope.IDs(), IncludeArchived: includeArchived})
		if err != nil {
			return err
		}
		for _, r := range rows {
			out = append(out, api.Outlet{ID: r.ID, Name: r.Name, Code: r.Code,
				Address: textPtr(r.Address), Phone: textPtr(r.Phone), ArchivedAt: r.ArchivedAt})
		}
		return nil
	})
	return out, err
}

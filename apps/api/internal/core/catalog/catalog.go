// Package catalog implements categories, products and variants (docs/specs/catalog.md).
//
// Every call runs in one tenant transaction for the business in the context. A write also records
// a change_log entry (entity "category" or "product"; a product carries its variants and modifier
// links) so devices pick it up on their next pull. Nothing is ever deleted: catalog rows are
// archived, because sold orders keep pointing at them.
package catalog

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"pos/api/internal/core/catalog/api"
	"pos/api/internal/core/catalog/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/tenant"
)

// Service implements api.Service.
type Service struct {
	runner *tenant.Runner
	// units carries the unit columns of the product import and export while the module retail.units is on (PAR-06);
	// nil leaves those columns ignored.
	units api.UnitsHook
}

var _ api.Service = (*Service)(nil)

// New returns the catalog over a tenant runner.
func New(r *tenant.Runner) *Service { return &Service{runner: r} }

// WithUnits wires the unit columns of the product import and export (the module retail.units implements the hook).
func (s *Service) WithUnits(h api.UnitsHook) *Service {
	s.units = h
	return s
}

// runTx is run for callers that also need the transaction itself (a hook of a module joins it).
func (s *Service) runTx(ctx context.Context, fn func(ctx context.Context, tx pgx.Tx, q *store.Queries, biz uuid.UUID) error) error {
	return s.runner.TxCtx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		biz, _ := tenant.BusinessID(ctx)
		return fn(ctx, tx, store.New(tx), biz)
	})
}

// readTx is read with the transaction.
func (s *Service) readTx(ctx context.Context, fn func(ctx context.Context, tx pgx.Tx, q *store.Queries, biz uuid.UUID) error) error {
	id, ok := tenant.BusinessID(ctx)
	if !ok {
		return tenant.ErrMissingBusiness
	}
	return s.runner.ReadTx(ctx, id, func(ctx context.Context, tx pgx.Tx) error {
		return fn(ctx, tx, store.New(tx), id)
	})
}

// run is a read-write transaction for the business of ctx.
func (s *Service) run(ctx context.Context, fn func(ctx context.Context, q *store.Queries, biz uuid.UUID) error) error {
	return s.runner.TxCtx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		biz, _ := tenant.BusinessID(ctx)
		return fn(ctx, store.New(tx), biz)
	})
}

// read is run for reads: the database refuses writes.
func (s *Service) read(ctx context.Context, fn func(ctx context.Context, q *store.Queries, biz uuid.UUID) error) error {
	id, ok := tenant.BusinessID(ctx)
	if !ok {
		return tenant.ErrMissingBusiness
	}
	return s.runner.ReadTx(ctx, id, func(ctx context.Context, tx pgx.Tx) error {
		return fn(ctx, store.New(tx), id)
	})
}

// notFound turns "no row" into the 404 problem and leaves other errors alone.
func notFound(err error, what string) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return apperr.ErrNotFound.WithDetail("%s tidak ditemukan.", what)
	}
	return err
}

// mapWrite turns a unique violation of a catalog key into its API conflict.
func mapWrite(err error) error {
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Code != "23505" {
		return err
	}
	switch {
	case strings.Contains(pg.ConstraintName, "sku"):
		return api.ErrSKUTaken
	case strings.HasSuffix(pg.ConstraintName, "_pkey"):
		return api.ErrIDTaken
	}
	return err
}

func change(ctx context.Context, q *store.Queries, biz uuid.UUID, entity string, id uuid.UUID, archived bool) error {
	op := api.OpUpsert
	if archived {
		op = api.OpArchive
	}
	return q.InsertChange(ctx, store.InsertChangeParams{BusinessID: biz, Entity: entity, EntityID: id, Op: op})
}

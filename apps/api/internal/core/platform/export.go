package platform

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/platform/api"
	"pos/api/internal/core/platform/store"
	"pos/api/internal/platform/tenant"
)

// ExportOptions are the tunables of full data exports (docs/PROJECT.md assumptions). Zero values
// take the defaults.
type ExportOptions struct {
	// TTL is how long a ready zip can be downloaded (default 7 days).
	TTL time.Duration
	// StaleAfter: a pending export older than this was cut off (restart) and is reported failed,
	// so the owner can start a new one (default 15 minutes).
	StaleAfter time.Duration
	// BuildTimeout bounds one build (default 5 minutes).
	BuildTimeout time.Duration
	Log          *slog.Logger
	Now          func() time.Time
}

func (o ExportOptions) withDefaults() ExportOptions {
	if o.TTL <= 0 {
		o.TTL = 7 * 24 * time.Hour
	}
	if o.StaleAfter <= 0 {
		o.StaleAfter = 15 * time.Minute
	}
	if o.BuildTimeout <= 0 {
		o.BuildTimeout = 5 * time.Minute
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return o
}

// Exports is the implementation of api.Exports. The zip is built in a goroutine of the API process
// right after the request is committed ("diproses di belakang", CORE-36 rule 2); the admin web polls
// the export until it is ready. An export cut off by a restart is reported failed after StaleAfter.
type Exports struct {
	run  *tenant.Runner
	opt  ExportOptions
	wg   sync.WaitGroup
	base context.Context
}

var _ api.Exports = (*Exports)(nil)

// NewExports returns the export service. Builds stop when base ends.
func NewExports(base context.Context, run *tenant.Runner, opt ExportOptions) *Exports {
	if base == nil {
		base = context.Background()
	}
	return &Exports{run: run, opt: opt.withDefaults(), base: base}
}

// Wait blocks until every background build has finished. For tests and shutdown.
func (e *Exports) Wait() { e.wg.Wait() }

const exportListLimit = 10

// Request implements api.Exports.
func (e *Exports) Request(ctx context.Context, businessID, id uuid.UUID, by api.Actor) (api.DataExport, error) {
	if !by.MembershipID.Valid {
		return api.DataExport{}, fmt.Errorf("export: a membership is required")
	}
	var out api.DataExport
	err := e.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		// One export at a time per business: a transaction lock so two requests cannot both pass.
		if _, err := tx.Exec(ctx, "select pg_advisory_xact_lock(hashtextextended('data_export:' || $1::text, 0))", businessID); err != nil {
			return fmt.Errorf("lock business: %w", err)
		}
		if _, err := q.PendingDataExport(ctx, store.PendingDataExportParams{
			BusinessID: businessID, StaleAfter: e.opt.Now().Add(-e.opt.StaleAfter),
		}); err == nil {
			return api.ErrExportInProgress
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("pending export: %w", err)
		}
		row, err := q.InsertDataExport(ctx, store.InsertDataExportParams{
			ID: id, BusinessID: businessID, RequestedBy: by.MembershipID.UUID, RequestedByUser: by.UserID,
			CreatedAt: e.opt.Now(),
		})
		if err != nil {
			if uniqueViolation(err) {
				return api.ErrExportInProgress
			}
			return fmt.Errorf("insert export: %w", err)
		}
		if err := writeAudit(ctx, q, businessID, by, api.ActionExportRequested, api.AuditTargetDataExport, id, map[string]any{}); err != nil {
			return err
		}
		out = e.toExport(store.GetDataExportRow(row))
		return nil
	})
	if err != nil {
		return api.DataExport{}, err
	}
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		e.build(businessID, id)
	}()
	return out, nil
}

// build makes the zip and stores it, or records why it failed. It never panics the process.
func (e *Exports) build(businessID, id uuid.UUID) {
	ctx, cancel := context.WithTimeout(e.base, e.opt.BuildTimeout)
	defer cancel()
	ctx = tenant.WithBusiness(ctx, businessID)
	var (
		zipped []byte
		counts map[string]int
		err    error
	)
	func() {
		defer func() {
			if p := recover(); p != nil {
				err = fmt.Errorf("export panicked: %v", p)
			}
		}()
		err = e.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
			var berr error
			zipped, counts, berr = buildExportZip(ctx, tx, businessID)
			return berr
		})
	}()
	// Record the outcome with a fresh context: a timed-out build must still be marked failed.
	wctx, wcancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer wcancel()
	if err != nil {
		e.opt.Log.Error("data export failed", "business_id", businessID, "export_id", id, "err", err)
		ferr := e.run.Tx(wctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
			return store.New(tx).FailDataExport(ctx, store.FailDataExportParams{
				BusinessID: businessID, ID: id, Error: pgtype.Text{String: "Ekspor gagal dibuat. Coba lagi.", Valid: true},
			})
		})
		if ferr != nil {
			e.opt.Log.Error("data export: mark failed", "export_id", id, "err", ferr)
		}
		return
	}
	sum := sha256.Sum256(zipped)
	rc, _ := json.Marshal(counts)
	expires := e.opt.Now().Add(e.opt.TTL)
	name := fmt.Sprintf("ekspor-data-%s.zip", e.opt.Now().UTC().Format("20060102-150405"))
	ferr := e.run.Tx(wctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		return store.New(tx).FinishDataExport(ctx, store.FinishDataExportParams{
			BusinessID: businessID, ID: id,
			FileName: pgtype.Text{String: name, Valid: true}, FileSize: pgtype.Int8{Int64: int64(len(zipped)), Valid: true},
			FileSha256: pgtype.Text{String: hex.EncodeToString(sum[:]), Valid: true},
			Content:    zipped, RowCounts: rc, ExpiresAt: &expires,
		})
	})
	if ferr != nil {
		e.opt.Log.Error("data export: store zip", "export_id", id, "err", ferr)
	}
}

// Get implements api.Exports.
func (e *Exports) Get(ctx context.Context, businessID, id uuid.UUID) (api.DataExport, error) {
	var out api.DataExport
	err := e.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		row, err := store.New(tx).GetDataExport(ctx, store.GetDataExportParams{BusinessID: businessID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrExportNotFound
		}
		if err != nil {
			return fmt.Errorf("read export: %w", err)
		}
		out = e.toExport(row)
		return nil
	})
	return out, err
}

// List implements api.Exports.
func (e *Exports) List(ctx context.Context, businessID uuid.UUID) ([]api.DataExport, error) {
	var out []api.DataExport
	err := e.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := store.New(tx).ListDataExports(ctx, store.ListDataExportsParams{BusinessID: businessID, RowLimit: exportListLimit})
		if err != nil {
			return fmt.Errorf("list exports: %w", err)
		}
		out = make([]api.DataExport, 0, len(rows))
		for _, r := range rows {
			out = append(out, e.toExport(store.GetDataExportRow(r)))
		}
		return nil
	})
	return out, err
}

// Download implements api.Exports.
func (e *Exports) Download(ctx context.Context, businessID, id uuid.UUID, by api.Actor) (api.ExportFile, error) {
	var out api.ExportFile
	err := e.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		row, err := q.GetDataExportFile(ctx, store.GetDataExportFileParams{BusinessID: businessID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrExportNotFound
		}
		if err != nil {
			return fmt.Errorf("read export file: %w", err)
		}
		if row.Status != api.ExportReady || row.Content == nil {
			return api.ErrExportNotReady
		}
		if row.ExpiresAt == nil || !e.opt.Now().Before(*row.ExpiresAt) {
			return api.ErrExportExpired
		}
		if err := writeAudit(ctx, q, businessID, by, api.ActionExportDownloaded, api.AuditTargetDataExport, id,
			map[string]any{"file_name": row.FileName.String}); err != nil {
			return err
		}
		out = api.ExportFile{Name: row.FileName.String, Content: row.Content}
		return nil
	})
	return out, err
}

func (e *Exports) toExport(r store.GetDataExportRow) api.DataExport {
	out := api.DataExport{
		ID: r.ID, Status: r.Status, FileName: r.FileName.String, Error: r.Error.String,
		CreatedAt: r.CreatedAt, FinishedAt: r.FinishedAt, ExpiresAt: r.ExpiresAt, RowCounts: map[string]int{},
	}
	if r.FileSize.Valid {
		v := r.FileSize.Int64
		out.FileSize = &v
	}
	if len(r.RowCounts) > 0 {
		_ = json.Unmarshal(r.RowCounts, &out.RowCounts)
	}
	if out.Status == api.ExportPending && e.opt.Now().Sub(r.CreatedAt) > e.opt.StaleAfter {
		out.Status = api.ExportFailed
		out.Error = "Ekspor terputus. Coba lagi."
	}
	return out
}

// writeAudit writes one audit_log row for an account action of this domain.
func writeAudit(ctx context.Context, q *store.Queries, businessID uuid.UUID, by api.Actor, action, targetType string, target uuid.UUID, data map[string]any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("audit data: %w", err)
	}
	if _, err := q.InsertAuditLog(ctx, store.InsertAuditLogParams{
		BusinessID: businessID, ActorMembershipID: by.MembershipID, ActorUserID: by.UserID, DeviceID: by.DeviceID,
		Action: action, TargetType: pgtype.Text{String: targetType, Valid: true},
		TargetID: uuid.NullUUID{UUID: target, Valid: target != uuid.Nil}, Data: raw,
	}); err != nil {
		return fmt.Errorf("audit %s: %w", action, err)
	}
	return nil
}

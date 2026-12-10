package platform

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/platform/api"
	"pos/api/internal/core/platform/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/tenant"
)

// Audit is the implementation of api.AuditLog: read only. audit_log is append only in the
// database (trigger), so nothing in the app can change or delete an entry.
type Audit struct {
	run *tenant.Runner
}

var _ api.AuditLog = (*Audit)(nil)

// NewAudit returns the audit reader.
func NewAudit(run *tenant.Runner) *Audit { return &Audit{run: run} }

const (
	auditDefaultLimit = 50
	auditMaxLimit     = 200
)

// Search implements api.AuditLog.
func (a *Audit) Search(ctx context.Context, businessID uuid.UUID, f api.AuditFilter) ([]api.AuditEntry, string, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = auditDefaultLimit
	}
	limit = min(limit, auditMaxLimit)
	var before pgtype.Int8
	if f.Cursor != "" {
		n, err := strconv.ParseInt(f.Cursor, 10, 64)
		if err != nil || n <= 0 {
			return nil, "", api.ErrAuditCursorBroken
		}
		before = pgtype.Int8{Int64: n, Valid: true}
	}
	if f.From != nil && f.To != nil && f.To.Before(*f.From) {
		return nil, "", apperr.ErrValidation.WithField("to", "before_from", "Tanggal akhir sebelum tanggal awal")
	}
	if f.Outlets != nil && len(f.Outlets) == 0 {
		return []api.AuditEntry{}, "", nil // a restricted member with no outlet sees nothing
	}

	var out []api.AuditEntry
	next := ""
	err := a.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		p := store.SearchAuditLogParams{
			BusinessID: businessID, BeforeID: before, RowLimit: int32(limit + 1),
			Action: optText(f.Action), TargetType: optText(f.TargetType), OutletIds: f.Outlets,
		}
		if f.ActorID != nil {
			p.ActorMembershipID = uuid.NullUUID{UUID: *f.ActorID, Valid: true}
		}
		if f.OutletID != nil {
			p.OutletID = uuid.NullUUID{UUID: *f.OutletID, Valid: true}
		}
		if f.From != nil || f.To != nil {
			tz, err := q.BusinessTimezone(ctx, businessID)
			if err != nil {
				return fmt.Errorf("business timezone: %w", err)
			}
			loc, err := time.LoadLocation(tz)
			if err != nil {
				loc = time.FixedZone("WIB", 7*3600)
			}
			if f.From != nil {
				t := localMidnight(*f.From, loc)
				p.FromAt = &t
			}
			if f.To != nil {
				t := localMidnight(f.To.AddDate(0, 0, 1), loc) // the start of the next local day
				p.ToAt = &t
			}
		}
		rows, err := q.SearchAuditLog(ctx, p)
		if err != nil {
			return fmt.Errorf("search audit log: %w", err)
		}
		if len(rows) > limit {
			rows = rows[:limit]
			next = strconv.FormatInt(rows[len(rows)-1].ID, 10)
		}
		out = make([]api.AuditEntry, 0, len(rows))
		for _, r := range rows {
			out = append(out, auditEntry(r))
		}
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	return out, next, nil
}

func auditEntry(r store.SearchAuditLogRow) api.AuditEntry {
	data := json.RawMessage(r.Data)
	if len(data) == 0 {
		data = json.RawMessage("{}")
	}
	device := ""
	if r.DeviceCode.Valid {
		device = r.DeviceCode.String
		if r.DeviceName.Valid && r.DeviceName.String != "" {
			device += " · " + r.DeviceName.String
		}
	}
	return api.AuditEntry{
		ID: r.ID, Action: r.Action, TargetType: r.TargetType.String, TargetID: r.TargetID,
		ActorID: r.ActorMembershipID, ActorName: r.ActorName.String,
		ApproverID: r.ApprovedBy, ApproverName: r.ApproverName.String,
		DeviceID: r.DeviceID, DeviceName: device,
		OutletID: r.OutletID, OutletName: r.OutletName.String,
		Data: data, CreatedAt: r.CreatedAt,
	}
}

func localMidnight(d time.Time, loc *time.Location) time.Time {
	return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, loc).UTC()
}

func optText(s string) pgtype.Text {
	return pgtype.Text{String: s, Valid: s != ""}
}

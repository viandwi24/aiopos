package api

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/platform/apperr"
)

// Audit actions written by the platform domain itself (CORE-35, CORE-36, US-152).
const (
	ActionExportRequested    = "export.requested"
	ActionExportDownloaded   = "export.downloaded"
	ActionSupportGranted     = "support_access.granted"
	ActionSupportRevoked     = "support_access.revoked"
	ActionSupportUsed        = "support_access.used"
	AuditTargetDataExport    = "data_export"
	AuditTargetSupportAccess = "support_access"
)

// Problem codes (docs/architecture/api-conventions.md section 3).
var (
	ErrExportNotFound    = apperr.New(apperr.KindNotFound, "export_not_found", "Ekspor tidak ditemukan")
	ErrExportInProgress  = apperr.New(apperr.KindConflict, "export_in_progress", "Ekspor lain masih dibuat")
	ErrExportNotReady    = apperr.New(apperr.KindConflict, "export_not_ready", "Ekspor belum siap")
	ErrExportExpired     = apperr.New(apperr.KindConflict, "export_expired", "Ekspor sudah kedaluwarsa, buat ekspor baru")
	ErrSupportNotFound   = apperr.New(apperr.KindNotFound, "support_access_not_found", "Izin akses dukungan tidak ditemukan")
	ErrSupportActive     = apperr.New(apperr.KindConflict, "support_access_active", "Masih ada izin akses dukungan yang aktif")
	ErrSupportNoGrant    = apperr.New(apperr.KindForbidden, "support_access_not_granted", "Pemilik belum memberi izin akses dukungan")
	ErrAuditCursorBroken = apperr.ErrValidation.WithField("cursor", "invalid", "Kursor tidak valid")
)

// AuditEntry is one audit_log row as the admin viewer shows it, with names resolved.
type AuditEntry struct {
	ID           int64
	Action       string
	TargetType   string // empty when none
	TargetID     uuid.NullUUID
	ActorID      uuid.NullUUID
	ActorName    string
	ApproverID   uuid.NullUUID
	ApproverName string
	DeviceID     uuid.NullUUID
	DeviceName   string // "K1 · Kasir depan"
	OutletID     uuid.NullUUID
	OutletName   string
	Data         json.RawMessage
	CreatedAt    time.Time
}

// AuditFilter narrows the audit list. From and To are local days of the business, both included.
type AuditFilter struct {
	From, To   *time.Time // dates (year, month, day are read)
	Action     string
	TargetType string
	ActorID    *uuid.UUID
	OutletID   *uuid.UUID
	// Outlets is the scope of a restricted member: nil means all, else only entries of these outlets.
	Outlets []uuid.UUID
	Cursor  string
	Limit   int
}

// AuditLog reads the audit log (CORE-35). There is no write or delete here on purpose.
type AuditLog interface {
	// Search returns one page, newest first, and the cursor of the next page ("" at the end).
	Search(ctx context.Context, businessID uuid.UUID, f AuditFilter) ([]AuditEntry, string, error)
}

// Export status.
const (
	ExportPending = "pending"
	ExportReady   = "ready"
	ExportFailed  = "failed"
)

// DataExport is one full data export (CORE-36).
type DataExport struct {
	ID         uuid.UUID
	Status     string
	FileName   string
	FileSize   *int64
	RowCounts  map[string]int
	Error      string
	CreatedAt  time.Time
	FinishedAt *time.Time
	ExpiresAt  *time.Time
}

// ExportFile is a ready export to send.
type ExportFile struct {
	Name    string
	Content []byte
}

// Exports builds and serves full data exports. Every call takes the membership of the owner who acts.
type Exports interface {
	// Request records a pending export and starts building it in the background.
	Request(ctx context.Context, businessID, id uuid.UUID, by Actor) (DataExport, error)
	Get(ctx context.Context, businessID, id uuid.UUID) (DataExport, error)
	List(ctx context.Context, businessID uuid.UUID) ([]DataExport, error)
	// Download returns the zip of a ready, unexpired export and writes the audit entry of the download.
	Download(ctx context.Context, businessID, id uuid.UUID, by Actor) (ExportFile, error)
}

// Support access status, decided at read time.
const (
	SupportActive  = "active"
	SupportExpired = "expired"
	SupportRevoked = "revoked"
)

// SupportGrant is one time-boxed, read-only support access granted by the owner (US-152).
type SupportGrant struct {
	ID            uuid.UUID
	Status        string
	Access        string
	Note          string
	StartsAt      time.Time
	ExpiresAt     time.Time
	RevokedAt     *time.Time
	GrantedByName string
	RevokedByName string
	CreatedAt     time.Time
}

// SupportAccess is the owner's side of support access, plus the check a support tool must make.
type SupportAccess interface {
	List(ctx context.Context, businessID uuid.UUID) ([]SupportGrant, error)
	Grant(ctx context.Context, businessID, id uuid.UUID, hours int, note string, by Actor) (SupportGrant, error)
	Revoke(ctx context.Context, businessID, id uuid.UUID, by Actor) (SupportGrant, error)
	// Use is for the platform support tool (#76): it fails with ErrSupportNoGrant unless a grant is
	// active now, and otherwise writes "support_access.used" with what was looked at to the audit log
	// of the business, so the owner sees every use.
	Use(ctx context.Context, businessID uuid.UUID, staffRef, what string) (SupportGrant, error)
}

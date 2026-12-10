package api

import (
	"context"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/platform/apperr"
)

// Statuses of a push of one journal entry to the external provider (accounting_sync_pushes.status).
const (
	PushPending = "pending"
	PushSending = "sending"
	PushSent    = "sent"
	PushFailed  = "failed"
)

// Mock modes, switched from the screen by testers.
const (
	MockModeOK   = "ok"
	MockModeFail = "fail"
)

// Limits of the sync surface.
const (
	MaxSyncKeyLength  = 200
	MaxSyncLabel      = 80
	MaxExternalCode   = 60
	MaxSyncMappings   = 200
	MaxSyncPushesPage = 200
)

// Errors of the sync surface. Codes are a contract: never rename.
var (
	ErrSyncUnavailable   = apperr.New(apperr.KindConflict, "accounting_sync_unavailable", "Sambungan akuntansi eksternal belum tersedia di lingkungan ini")
	ErrSyncNotConfigured = apperr.New(apperr.KindConflict, "accounting_sync_not_configured", "Kunci penyimpanan sambungan belum diatur di server")
	ErrSyncNoConnection  = apperr.New(apperr.KindConflict, "accounting_sync_no_connection", "Belum ada sambungan akuntansi")
	ErrSyncNotMock       = apperr.New(apperr.KindConflict, "accounting_sync_not_mock", "Hanya tersedia pada mode uji (tiruan)")
	ErrSyncInvalid       = apperr.New(apperr.KindUnprocessable, "accounting_sync_invalid", "Data sambungan tidak valid")
)

// SyncConnection is the owner's connection to the provider. The key is never part of it, only its last characters.
type SyncConnection struct {
	Provider      string
	Label         string
	KeyHint       string
	MockMode      string
	PushFrom      time.Time
	LastTestAt    *time.Time
	LastTestOK    *bool
	LastTestError string
}

// SyncStatus is the screen's state: what the server offers, the connection and the push counts.
type SyncStatus struct {
	// Provider is the server's provider code: "mock", or "none" when it is off.
	Provider   string
	Available  bool
	Mock       bool
	Connection *SyncConnection
	Pending    int64
	Sending    int64
	Sent       int64
	Failed     int64
	// Unmapped is how many active accounts have no provider code yet.
	Unmapped int
}

// SyncConnect creates or replaces the connection. Key is the provider's access key in clear, sealed at once.
type SyncConnect struct {
	Label string
	Key   string
}

// SyncMapping is one of our accounts with the provider's code for it.
type SyncMapping struct {
	AccountID    uuid.UUID
	Code         string
	Name         string
	Type         string
	ExternalCode string
}

// SyncMappingPut sets the provider code of an account; an empty code clears it.
type SyncMappingPut struct {
	AccountID    uuid.UUID
	ExternalCode string
}

// SyncPush is the delivery state of one journal entry.
type SyncPush struct {
	ID          uuid.UUID
	EntryID     uuid.UUID
	Date        time.Time
	SourceType  string
	Kind        string
	Memo        string
	Total       int64
	Status      string
	Attempts    int
	LastError   string
	ExternalRef string
	PushedAt    *time.Time
}

// SyncRunResult is what one run did.
type SyncRunResult struct {
	Enqueued int
	Sent     int
	Failed   int
}

// SyncService is the admin side of the connection. Every method answers ErrNotActive while the module is off.
type SyncService interface {
	SyncStatus(ctx context.Context, businessID uuid.UUID) (SyncStatus, error)
	SyncConnect(ctx context.Context, businessID uuid.UUID, actor Actor, in SyncConnect) (SyncConnection, error)
	SyncDisconnect(ctx context.Context, businessID uuid.UUID) error
	SyncTest(ctx context.Context, businessID uuid.UUID) (SyncConnection, error)
	SyncMappings(ctx context.Context, businessID uuid.UUID) ([]SyncMapping, error)
	SyncSetMappings(ctx context.Context, businessID uuid.UUID, items []SyncMappingPut) ([]SyncMapping, error)
	// SyncSimulate switches the sandbox between accepting and refusing pushes (mock mode only).
	SyncSimulate(ctx context.Context, businessID uuid.UUID, mode string) (SyncConnection, error)
	// SyncRun queues what is new and pushes what is pending, now.
	SyncRun(ctx context.Context, businessID uuid.UUID) (SyncRunResult, error)
	SyncPushes(ctx context.Context, businessID uuid.UUID, status string, limit int) ([]SyncPush, error)
	// SyncRetry puts one failed push (or every failed push when id is nil) back to pending and runs.
	SyncRetry(ctx context.Context, businessID uuid.UUID, id *uuid.UUID) (SyncRunResult, error)
}

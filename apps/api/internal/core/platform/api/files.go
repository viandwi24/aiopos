package api

import (
	"context"
	"io"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/platform/apperr"
)

// File kinds (files.kind).
const (
	FileProductImage = "product_image"
	FileLogo         = "logo"
)

// Problem codes of uploaded files (docs/architecture/api-conventions.md section 3).
var (
	ErrStorageQuota    = apperr.New(apperr.KindConflict, "storage_quota_exceeded", "Kuota penyimpanan habis. Lepas foto yang tidak dipakai atau hubungi dukungan.")
	ErrStorageDisabled = apperr.New(apperr.KindUnavailable, "storage_disabled", "Penyimpanan berkas belum diaktifkan di server ini")
	ErrFileIDTaken     = apperr.New(apperr.KindConflict, "id_taken", "ID berkas sudah dipakai")
)

// StoredFile is one uploaded image as the API reports it. Bytes, Width and Height describe the full version.
type StoredFile struct {
	ID          uuid.UUID
	Kind        string
	ContentType string
	Bytes       int64
	Width       int32
	Height      int32
	CreatedAt   time.Time
}

// UploadFile is one upload. ID empty: the server draws a UUIDv7. Data is the raw upload; the server decides what
// it is from its first bytes.
type UploadFile struct {
	ID   uuid.UUID
	Kind string
	Data []byte
}

// FileContent is an opened file. The caller closes Body.
type FileContent struct {
	Body        io.ReadCloser
	ContentType string
	Size        int64
}

// StorageUsage is the Penyimpanan block of the data page.
type StorageUsage struct {
	UsedBytes      int64
	QuotaBytes     int64
	FileCount      int64
	MaxUploadBytes int64
}

// Files stores uploaded images (docs/specs/platform.md "Penyimpanan berkas").
type Files interface {
	// Upload checks, shrinks and stores an image and records it. The file is not attached to anything yet.
	Upload(ctx context.Context, businessID uuid.UUID, in UploadFile, by Actor) (StoredFile, error)
	// Open returns the full image or the thumbnail of an active file of the business, or 404.
	Open(ctx context.Context, businessID, id uuid.UUID, thumb bool) (FileContent, error)
	// Usage returns bytes in use, the quota and the file count.
	Usage(ctx context.Context, businessID uuid.UUID) (StorageUsage, error)
	// SetLogo attaches a logo file to the business, or removes the logo when fileID is nil. It writes the
	// settings change_log row and an audit entry in the same transaction.
	SetLogo(ctx context.Context, businessID uuid.UUID, fileID *uuid.UUID, by Actor) (BusinessSettings, error)
}

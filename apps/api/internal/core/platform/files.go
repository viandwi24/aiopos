package platform

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/platform/api"
	"pos/api/internal/core/platform/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/storage"
	"pos/api/internal/platform/tenant"
)

// Files is the implementation of api.Files: uploaded images, their quota and the business logo.
//
// An upload is decoded and written again (EXIF gone), shrunk to a full version and a thumbnail, and its bytes go to
// the Store under a random key below the business prefix. The row in files is what authorises a read: a file is served
// only to the business that owns the row, and an id from another business is a plain 404.
type Files struct {
	run      *tenant.Runner
	store    storage.Store
	maxBytes int64
}

var _ api.Files = (*Files)(nil)

// NewFiles returns the files service. maxBytes <= 0 means storage.DefaultMaxBytes.
func NewFiles(run *tenant.Runner, st storage.Store, maxBytes int64) *Files {
	if maxBytes <= 0 {
		maxBytes = storage.DefaultMaxBytes
	}
	return &Files{run: run, store: st, maxBytes: maxBytes}
}

func (f *Files) enabled() bool {
	_, off := f.store.(storage.None)
	return !off
}

// Upload implements api.Files.
func (f *Files) Upload(ctx context.Context, businessID uuid.UUID, in api.UploadFile, by api.Actor) (api.StoredFile, error) {
	if !f.enabled() {
		return api.StoredFile{}, api.ErrStorageDisabled
	}
	if in.Kind != api.FileProductImage && in.Kind != api.FileLogo {
		return api.StoredFile{}, apperr.ErrValidation.WithField("kind", "invalid", "Jenis berkas harus product_image atau logo.")
	}
	if int64(len(in.Data)) > f.maxBytes {
		return api.StoredFile{}, apperr.ErrBodyTooLarge.WithDetail("Berkas paling besar %d KB.", f.maxBytes/1024)
	}
	img, err := storage.Process(in.Data)
	switch {
	case errors.Is(err, storage.ErrWebP):
		return api.StoredFile{}, apperr.ErrValidation.WithField("file", "unsupported_type", "Format WebP belum didukung. Pakai JPEG atau PNG.")
	case errors.Is(err, storage.ErrImageTooLarge):
		return api.StoredFile{}, apperr.ErrValidation.WithField("file", "too_many_pixels", "Gambar terlalu besar (maksimal 12 juta piksel).")
	case errors.Is(err, storage.ErrBusy):
		return api.StoredFile{}, apperr.ErrUnavailable.WithDetail("Server sedang memproses banyak gambar. Coba unggah lagi beberapa detik lagi.")
	case errors.Is(err, storage.ErrNotImage):
		return api.StoredFile{}, apperr.ErrValidation.WithField("file", "unsupported_type", "Berkas harus gambar JPEG atau PNG.")
	case err != nil:
		return api.StoredFile{}, fmt.Errorf("process upload: %w", err)
	}
	id := in.ID
	if id == uuid.Nil {
		if id, err = uuid.NewV7(); err != nil {
			return api.StoredFile{}, fmt.Errorf("file id: %w", err)
		}
	}
	key, err := storage.NewKey(businessID)
	if err != nil {
		return api.StoredFile{}, err
	}
	thumbKey := storage.ThumbKey(key)
	need := int64(len(img.Full) + len(img.Thumb))

	// Cheap pre-check so an over-quota business does not make the server write bytes only to delete them. The
	// real check runs under the lock below.
	var pre store.StorageUsageRow
	if err := f.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		pre, err = store.New(tx).StorageUsage(ctx, businessID)
		return err
	}); err != nil {
		return api.StoredFile{}, fmt.Errorf("storage usage: %w", err)
	}
	if pre.UsedBytes+need > pre.QuotaBytes {
		return api.StoredFile{}, api.ErrStorageQuota
	}

	// The bytes are written before the transaction, so a slow bucket never holds the settings row lock.
	if err := f.store.Put(ctx, key, img.Full, img.ContentType); err != nil {
		return api.StoredFile{}, fmt.Errorf("store full image: %w", err)
	}
	if err := f.store.Put(ctx, thumbKey, img.Thumb, img.ContentType); err != nil {
		_ = f.store.Delete(context.WithoutCancel(ctx), key)
		return api.StoredFile{}, fmt.Errorf("store thumbnail: %w", err)
	}

	var out api.StoredFile
	for attempt := 0; ; attempt++ {
		err = f.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
			q := store.New(tx)
			// One upload at a time per business, so two of them cannot both pass the quota check.
			if err := q.LockBusinessSettingsRow(ctx, businessID); err != nil {
				return fmt.Errorf("lock settings: %w", err)
			}
			u, err := q.StorageUsage(ctx, businessID)
			if err != nil {
				return fmt.Errorf("storage usage: %w", err)
			}
			if u.UsedBytes+need > u.QuotaBytes {
				return api.ErrStorageQuota
			}
			row, err := q.InsertFile(ctx, store.InsertFileParams{
				ID: id, BusinessID: businessID, Kind: in.Kind, StorageKey: key, ThumbKey: thumbKey,
				ContentType: img.ContentType, Bytes: int64(len(img.Full)), ThumbBytes: int64(len(img.Thumb)),
				Width: int32(img.Width), Height: int32(img.Height), Sha256: img.SHA256, CreatedBy: by.MembershipID,
			})
			if err != nil {
				var pg *pgconn.PgError
				if errors.As(err, &pg) && pg.Code == "23505" && strings.HasSuffix(pg.ConstraintName, "_pkey") {
					return api.ErrFileIDTaken
				}
				return fmt.Errorf("insert file: %w", err)
			}
			out = api.StoredFile{
				ID: row.ID, Kind: row.Kind, ContentType: row.ContentType, Bytes: row.Bytes,
				Width: row.Width, Height: row.Height, CreatedAt: row.CreatedAt,
			}
			return nil
		})
		if errors.Is(err, api.ErrFileIDTaken) && attempt < 3 {
			// The id is held by some file already, maybe of another business. Answering 409 would tell the caller
			// that, so the server just takes a fresh id; the client uses the id of the answer.
			if id, err = uuid.NewV7(); err != nil {
				return api.StoredFile{}, fmt.Errorf("file id: %w", err)
			}
			continue
		}
		break
	}
	if err != nil { // the transaction did not commit: do not leave bytes nobody points at
		_ = f.store.Delete(context.WithoutCancel(ctx), key)
		_ = f.store.Delete(context.WithoutCancel(ctx), thumbKey)
		return api.StoredFile{}, err
	}
	return out, nil
}

// Open implements api.Files.
func (f *Files) Open(ctx context.Context, businessID, id uuid.UUID, thumb bool) (api.FileContent, error) {
	if !f.enabled() {
		return api.FileContent{}, api.ErrStorageDisabled
	}
	var row store.GetFileRow
	err := f.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		row, err = store.New(tx).GetFile(ctx, store.GetFileParams{BusinessID: businessID, ID: id})
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return api.FileContent{}, apperr.ErrNotFound.WithDetail("Berkas tidak ditemukan.")
	}
	if err != nil {
		return api.FileContent{}, fmt.Errorf("read file %s: %w", id, err)
	}
	key, size := row.StorageKey, row.Bytes
	if thumb {
		key, size = row.ThumbKey, row.ThumbBytes
	}
	body, err := f.store.Open(ctx, key)
	if errors.Is(err, storage.ErrNotFound) {
		return api.FileContent{}, apperr.ErrNotFound.WithDetail("Berkas tidak ditemukan.")
	}
	if err != nil {
		return api.FileContent{}, fmt.Errorf("open file %s: %w", id, err)
	}
	return api.FileContent{Body: body, ContentType: row.ContentType, Size: size}, nil
}

// Usage implements api.Files.
func (f *Files) Usage(ctx context.Context, businessID uuid.UUID) (api.StorageUsage, error) {
	var out api.StorageUsage
	err := f.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		u, err := store.New(tx).StorageUsage(ctx, businessID)
		if err != nil {
			return fmt.Errorf("storage usage: %w", err)
		}
		out = api.StorageUsage{UsedBytes: u.UsedBytes, QuotaBytes: u.QuotaBytes, FileCount: u.FileCount, MaxUploadBytes: f.maxBytes}
		return nil
	})
	return out, err
}

// SetLogo implements api.Files.
func (f *Files) SetLogo(ctx context.Context, businessID uuid.UUID, fileID *uuid.UUID, by api.Actor) (api.BusinessSettings, error) {
	var out api.BusinessSettings
	err := f.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		cur, err := q.GetBusinessSettingsForUpdate(ctx, businessID)
		if err != nil {
			return fmt.Errorf("read settings: %w", err)
		}
		before := nullUUIDPtr(cur.LogoFileID)
		same := (before == nil && fileID == nil) || (before != nil && fileID != nil && *before == *fileID)
		if !same {
			next := uuid.NullUUID{}
			if fileID != nil {
				next = uuid.NullUUID{UUID: *fileID, Valid: true}
			}
			if err := q.SetLogoFile(ctx, store.SetLogoFileParams{BusinessID: businessID, LogoFileID: next}); err != nil {
				var pg *pgconn.PgError
				if errors.As(err, &pg) && (pg.Code == "23503" || (pg.Code == "P0001" && strings.Contains(pg.Message, "logo_file_id"))) {
					return apperr.ErrValidation.WithField("file_id", "invalid", "Berkas logo tidak ditemukan. Unggah logonya lagi.")
				}
				return fmt.Errorf("set logo: %w", err)
			}
			if err := RecordSettingsChange(ctx, tx, businessID); err != nil {
				return err
			}
			data, _ := json.Marshal(map[string]any{"changes": []fieldChange{{Field: "logo_file_id", From: before, To: fileID}}})
			if _, err := q.InsertAuditLog(ctx, store.InsertAuditLogParams{
				BusinessID: businessID, ActorMembershipID: by.MembershipID, ActorUserID: by.UserID, DeviceID: by.DeviceID,
				Action: SettingsAuditAction, TargetType: pgtype.Text{String: SettingsEntity, Valid: true},
				TargetID: uuid.NullUUID{UUID: businessID, Valid: true}, Data: data,
			}); err != nil {
				return fmt.Errorf("audit: %w", err)
			}
		}
		row, err := q.GetBusinessSettings(ctx, businessID)
		if err != nil {
			return fmt.Errorf("read settings: %w", err)
		}
		out = fromRow(store.GetBusinessSettingsForUpdateRow(row))
		return nil
	})
	return out, err
}

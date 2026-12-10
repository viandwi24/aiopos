// Package storage keeps the bytes of uploaded files (product photos, business logos) behind a small
// interface, so the rest of the server never knows whether they sit on a volume or in an S3 bucket
// (docs/specs/platform.md "Penyimpanan berkas").
//
// Keys are chosen by the server: "<business id>/<random hex>", never from a name the user sent. A key
// that does not have that shape is refused by every driver, which also closes path traversal.
package storage

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/google/uuid"
)

// Drivers (STORAGE_DRIVER).
const (
	DriverLocal = "local"
	DriverS3    = "s3"
	DriverNone  = "none"
)

// DefaultMaxBytes is the largest upload accepted when STORAGE_MAX_BYTES is not set: 2 MB per file.
const DefaultMaxBytes int64 = 2 << 20

var (
	// ErrDisabled: STORAGE_DRIVER=none, so no file can be kept or served.
	ErrDisabled = errors.New("storage: disabled")
	// ErrNotFound: no object under that key.
	ErrNotFound = errors.New("storage: not found")
	// ErrBadKey: the key does not have the shape NewKey makes.
	ErrBadKey = errors.New("storage: invalid key")
)

// Store keeps and serves objects. Handlers use Store only; Delete is for the service that has to undo a
// Put whose database row did not commit (files are never deleted on purpose: they are archived).
type Store interface {
	Put(ctx context.Context, key string, data []byte, contentType string) error
	Open(ctx context.Context, key string) (io.ReadCloser, error)
	Delete(ctx context.Context, key string) error
}

// NewKey returns a fresh random key under the business prefix. A thumbnail uses the same key with a ".t" suffix.
func NewKey(businessID uuid.UUID) (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("storage key: %w", err)
	}
	return businessID.String() + "/" + hex.EncodeToString(b[:]), nil
}

// ThumbKey is the key of the thumbnail that goes with the key of the full image.
func ThumbKey(key string) string { return key + ".t" }

// validKey accepts "<uuid>/<hex>" with an optional ".t" suffix and nothing else.
func validKey(key string) bool {
	biz, name, ok := strings.Cut(key, "/")
	if !ok {
		return false
	}
	if _, err := uuid.Parse(biz); err != nil || len(biz) != 36 {
		return false
	}
	name = strings.TrimSuffix(name, ".t")
	if len(name) != 32 {
		return false
	}
	for _, c := range name {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// Config selects and configures a driver.
type Config struct {
	Driver   string
	LocalDir string
	S3       S3Config
}

// Open builds the driver named in cfg.
func Open(cfg Config) (Store, error) {
	switch cfg.Driver {
	case DriverLocal:
		return NewLocal(cfg.LocalDir)
	case DriverS3:
		return NewS3(cfg.S3)
	case DriverNone, "":
		return None{}, nil
	default:
		return nil, fmt.Errorf("storage: unknown driver %q", cfg.Driver)
	}
}

// None refuses everything: file features are off.
type None struct{}

func (None) Put(context.Context, string, []byte, string) error { return ErrDisabled }
func (None) Open(context.Context, string) (io.ReadCloser, error) {
	return nil, ErrDisabled
}
func (None) Delete(context.Context, string) error { return ErrDisabled }

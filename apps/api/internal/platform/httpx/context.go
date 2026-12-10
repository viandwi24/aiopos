package httpx

import (
	"context"
	"log/slog"
)

type ctxKey int

const (
	keyLogger ctxKey = iota
	keyRequestID
	keyFields
)

// WithLogger stores the request-scoped logger (already carries request_id).
func WithLogger(ctx context.Context, l *slog.Logger) context.Context {
	return context.WithValue(ctx, keyLogger, l)
}

// LoggerFrom returns the request logger, or the default logger outside a request.
func LoggerFrom(ctx context.Context) *slog.Logger {
	if l, ok := ctx.Value(keyLogger).(*slog.Logger); ok && l != nil {
		return l
	}
	return slog.Default()
}

// RequestIDFrom returns the id set by RequestID, or "".
func RequestIDFrom(ctx context.Context) string {
	id, _ := ctx.Value(keyRequestID).(string)
	return id
}

func withRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, keyRequestID, id)
}

// Fields are the request attributes that are known only after authentication. AccessLog puts an
// empty one in the context; the auth middleware fills it with SetActor, and AccessLog writes
// business_id and device_id from it (observability.md section 1).
type Fields struct{ BusinessID, DeviceID string }

// WithFields stores a fresh Fields in ctx and returns it.
func WithFields(ctx context.Context) (context.Context, *Fields) {
	f := &Fields{}
	return context.WithValue(ctx, keyFields, f), f
}

// SetActor records the business and device of the authenticated caller for the access log. It does
// nothing outside a request that has Fields. Empty values leave the field unset.
func SetActor(ctx context.Context, businessID, deviceID string) {
	if f, ok := ctx.Value(keyFields).(*Fields); ok {
		f.BusinessID, f.DeviceID = businessID, deviceID
	}
}

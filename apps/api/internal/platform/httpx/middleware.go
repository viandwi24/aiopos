package httpx

import (
	"bufio"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/platform/apperr"
)

// Middleware wraps a handler.
type Middleware func(http.Handler) http.Handler

// Chain applies middleware so the first one is the outermost.
func Chain(h http.Handler, mws ...Middleware) http.Handler {
	for i := len(mws) - 1; i >= 0; i-- {
		h = mws[i](h)
	}
	return h
}

// maxRequestIDLen bounds a caller-supplied id so it cannot flood logs.
const maxRequestIDLen = 64

// RequestID reuses a sane inbound X-Request-Id or makes a new one, echoes it on the response and
// puts a logger that carries it into the context.
func RequestID(base *slog.Logger) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id := r.Header.Get("X-Request-Id")
			if !validRequestID(id) {
				id = uuid.Must(uuid.NewV7()).String()
			}
			w.Header().Set("X-Request-Id", id)
			ctx := withRequestID(r.Context(), id)
			ctx = WithLogger(ctx, base.With("request_id", id))
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func validRequestID(s string) bool {
	if s == "" || len(s) > maxRequestIDLen {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		ok := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.'
		if !ok {
			return false
		}
	}
	return true
}

// statusWriter records what was sent. It implements Unwrap so http.ResponseController
// (Flush for SSE, deadlines) keeps working through it.
type statusWriter struct {
	http.ResponseWriter
	status int
	bytes  int
	wrote  bool
}

func (w *statusWriter) WriteHeader(code int) {
	if !w.wrote {
		w.status, w.wrote = code, true
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if !w.wrote {
		w.status, w.wrote = http.StatusOK, true
	}
	n, err := w.ResponseWriter.Write(b)
	w.bytes += n
	return n, err
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *statusWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h, ok := w.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("httpx: hijack not supported")
	}
	return h.Hijack()
}

// AccessLog writes one structured line per request. It logs the route pattern, never the query
// string, headers or body, so tokens, phone numbers and OTPs cannot reach the logs.
func AccessLog() Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
			ctx, fields := WithFields(r.Context())
			rr := r.WithContext(ctx) // the mux records the matched pattern on the request it is given
			next.ServeHTTP(sw, rr)
			route := rr.Pattern
			if route == "" {
				route = "unmatched"
			}
			attrs := []any{
				"method", r.Method,
				"route", route,
				"status", sw.status,
				"bytes", sw.bytes,
				"duration_ms", float64(time.Since(start).Microseconds()) / 1000,
			}
			if fields.BusinessID != "" {
				attrs = append(attrs, "business_id", fields.BusinessID)
			}
			if fields.DeviceID != "" {
				attrs = append(attrs, "device_id", fields.DeviceID)
			}
			LoggerFrom(r.Context()).Info("request", attrs...)
		})
	}
}

// Recover turns a panic into a 500 problem and logs the stack. http.ErrAbortHandler passes through.
func Recover() Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				rec := recover()
				if rec == nil {
					return
				}
				if rec == http.ErrAbortHandler {
					panic(rec)
				}
				LoggerFrom(r.Context()).Error("panic", "panic", rec, "stack", string(debug.Stack()))
				if sw, ok := w.(*statusWriter); ok && sw.wrote {
					return // headers already sent; nothing sane left to say
				}
				WriteProblem(w, r, apperr.ErrInternal)
			}()
			next.ServeHTTP(w, r)
		})
	}
}

// BodyLimit rejects bodies over max bytes (413 payload_too_large when the handler reads them).
func BodyLimit(max int64) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.ContentLength > max {
				WriteProblem(w, r, apperr.ErrBodyTooLarge)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, max)
			next.ServeHTTP(w, r)
		})
	}
}

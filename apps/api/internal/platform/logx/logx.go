// Package logx builds the structured logger (docs/engineering/observability.md section 1):
// one JSON line per event with ts, level and msg, plus request fields added by httpx.
//
// What must never reach a log (docs/architecture/security.md section 4): passwords, PINs, tokens,
// OTP codes, pairing codes, full phone numbers, raw webhook bodies. Log IDs, and use MaskPhone
// when a phone number is truly needed.
package logx

import (
	"io"
	"log/slog"
	"strings"
)

// New returns a JSON logger. Time is UTC under the key "ts", levels are lower case.
func New(w io.Writer, level slog.Level) *slog.Logger {
	return slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{
		Level: level,
		ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
			if len(groups) > 0 {
				return a
			}
			switch a.Key {
			case slog.TimeKey:
				a.Key = "ts"
				a.Value = slog.TimeValue(a.Value.Time().UTC())
			case slog.LevelKey:
				a.Value = slog.StringValue(strings.ToLower(a.Value.String()))
			}
			return a
		},
	}))
}

// ParseLevel maps debug, info, warn, error (any case) to a level; unknown values mean info.
func ParseLevel(s string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// MaskPhone hides the middle of a phone number: "+6281234567890" -> "0812****7890".
// Numbers too short to mask safely become "****".
func MaskPhone(phone string) string {
	digits := make([]byte, 0, len(phone))
	for i := 0; i < len(phone); i++ {
		if phone[i] >= '0' && phone[i] <= '9' {
			digits = append(digits, phone[i])
		}
	}
	d := string(digits)
	if strings.HasPrefix(d, "62") {
		d = "0" + d[2:]
	}
	if len(d) < 9 {
		return "****"
	}
	return d[:4] + "****" + d[len(d)-4:]
}

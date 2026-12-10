package logx

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"testing"
)

func TestNewWritesJSONWithTsLevelMsg(t *testing.T) {
	var buf bytes.Buffer
	New(&buf, slog.LevelInfo).Info("hello", "request_id", "r1")
	var m map[string]any
	if err := json.Unmarshal(buf.Bytes(), &m); err != nil {
		t.Fatalf("not json: %v: %s", err, buf.String())
	}
	if m["msg"] != "hello" || m["level"] != "info" || m["request_id"] != "r1" {
		t.Fatalf("unexpected line: %v", m)
	}
	ts, _ := m["ts"].(string)
	if ts == "" || ts[len(ts)-1] != 'Z' {
		t.Fatalf("ts must be UTC RFC 3339, got %q", ts)
	}
	if _, bad := m["time"]; bad {
		t.Fatal("time key must be renamed to ts")
	}
}

func TestNewHonoursLevel(t *testing.T) {
	var buf bytes.Buffer
	New(&buf, slog.LevelWarn).Info("quiet")
	if buf.Len() != 0 {
		t.Fatalf("info should be dropped at warn level: %s", buf.String())
	}
}

func TestParseLevel(t *testing.T) {
	cases := map[string]slog.Level{"debug": slog.LevelDebug, "WARN": slog.LevelWarn, "error": slog.LevelError, "": slog.LevelInfo, "nope": slog.LevelInfo}
	for in, want := range cases {
		if got := ParseLevel(in); got != want {
			t.Errorf("ParseLevel(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestMaskPhone(t *testing.T) {
	cases := map[string]string{
		"+6281234567890": "0812****7890",
		"081234567890":   "0812****7890",
		"6281234567890":  "0812****7890",
		"0812":           "****",
		"":               "****",
	}
	for in, want := range cases {
		if got := MaskPhone(in); got != want {
			t.Errorf("MaskPhone(%q) = %q, want %q", in, got, want)
		}
	}
}

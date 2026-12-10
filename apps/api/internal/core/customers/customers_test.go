package customers

import (
	"testing"
	"time"
)

func TestNormalizePhone(t *testing.T) {
	for in, want := range map[string]string{
		"0812-3456-7890":    "081234567890",
		"+62 812 3456 7890": "081234567890",
		"62812.3456.7890":   "081234567890",
		"(0274) 555123":     "0274555123",
	} {
		if got, ok := NormalizePhone(in); !ok || got != want {
			t.Errorf("%q = %q %v, want %q", in, got, ok, want)
		}
	}
	for _, bad := range []string{"", "12345", "0812abc", "08123456789012345678", "0812+3456"} {
		if got, ok := NormalizePhone(bad); ok {
			t.Errorf("%q accepted as %q", bad, got)
		}
	}
}

func TestLatestChangeWinsPerField(t *testing.T) {
	t0 := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	ft := readFieldTimes(fieldTimes{"name": t0}.json())
	if ft.newer("name", t0.Add(-time.Second)) || !ft.newer("name", t0) || !ft.newer("name", t0.Add(time.Second)) || !ft.newer("note", t0.Add(-time.Hour)) {
		t.Fatalf("newer: %v", ft)
	}
	if d := daysOverdue(t0, t0.AddDate(0, 0, 3)); d != 3 {
		t.Fatalf("days overdue %d", d)
	}
	if d := daysOverdue(t0.AddDate(0, 0, 1), t0); d != 0 {
		t.Fatalf("not yet due %d", d)
	}
}

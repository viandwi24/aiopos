package devices

import (
	"testing"
	"time"
)

func TestIdle(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	limit := 3 * 24 * time.Hour
	ago := func(d time.Duration) *time.Time { x := now.Add(-d); return &x }
	paired := now.Add(-10 * 24 * time.Hour)
	for name, c := range map[string]struct {
		push, pull *time.Time
		revoked    bool
		paired     time.Time
		want       bool
	}{
		"never synced, paired long ago":  {nil, nil, false, paired, true},
		"never synced, paired today":     {nil, nil, false, now.Add(-time.Hour), false},
		"push just inside the limit":     {ago(limit), nil, false, paired, false},
		"push just past the limit":       {ago(limit + time.Second), nil, false, paired, true},
		"the later of push and pull":     {ago(5 * 24 * time.Hour), ago(time.Hour), false, paired, false},
		"a revoked device is never idle": {nil, nil, true, paired, false},
	} {
		if got := idle(now, limit, c.paired, c.push, c.pull, c.revoked); got != c.want {
			t.Errorf("%s: idle = %v, want %v", name, got, c.want)
		}
	}
}

package dailytally

import (
	"testing"
	"time"
)

func TestHourStartIsAWholeUTCHour(t *testing.T) {
	jkt := time.FixedZone("WIB", 7*3600)
	got := hourStart(time.Date(2026, 12, 9, 6, 59, 59, 999, jkt)) // 23:59:59 UTC on the 8th
	if want := time.Date(2026, 12, 8, 23, 0, 0, 0, time.UTC); !got.Equal(want) || got.Location() != time.UTC {
		t.Fatalf("hourStart = %v, want %v", got, want)
	}
}

func TestDayRangeFollowsTheBusinessZone(t *testing.T) {
	jkt, _ := time.LoadLocation("Asia/Jakarta")
	from, to, err := dayRange("2026-12-09", jkt)
	if err != nil {
		t.Fatal(err)
	}
	// 9 December in Jakarta starts at 17:00 UTC on the 8th: a sale at 23:30 Jakarta time on the 8th
	// belongs to the 8th, not to the next UTC day.
	if want := time.Date(2026, 12, 8, 17, 0, 0, 0, time.UTC); !from.Equal(want) {
		t.Errorf("from = %v, want %v", from, want)
	}
	if want := time.Date(2026, 12, 9, 17, 0, 0, 0, time.UTC); !to.Equal(want) {
		t.Errorf("to = %v, want %v", to, want)
	}
}

func TestDayRangeHandlesAShortDay(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skip("no tzdata for America/New_York")
	}
	from, to, err := dayRange("2026-03-08", ny) // clocks go forward: 23 hours
	if err != nil {
		t.Fatal(err)
	}
	if d := to.Sub(from); d != 23*time.Hour {
		t.Fatalf("the day is %v long, want 23h", d)
	}
}

func TestDayRangeRefusesANonDate(t *testing.T) {
	for _, in := range []string{"", "2026-13-01", "09-12-2026", "kemarin", "2026-12-09T10:00:00Z"} {
		if _, _, err := dayRange(in, time.UTC); err == nil {
			t.Errorf("dayRange(%q) accepted", in)
		}
	}
}

package dailytally

import (
	"fmt"
	"time"
)

// hourStart is the full UTC hour an event belongs to. Hours are kept in UTC; the reader converts.
func hourStart(t time.Time) time.Time { return t.UTC().Truncate(time.Hour) }

// dayRange is the UTC range [from, to) of one local day in loc. date is YYYY-MM-DD.
func dayRange(date string, loc *time.Location) (from, to time.Time, err error) {
	d, err := time.ParseInLocation("2006-01-02", date, loc)
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("tanggal %q bukan YYYY-MM-DD", date)
	}
	return d.UTC(), d.AddDate(0, 0, 1).UTC(), nil
}

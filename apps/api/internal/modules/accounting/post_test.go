package accounting

import (
	"testing"

	"github.com/google/uuid"
)

func TestPlugIsMeasured(t *testing.T) {
	l := newLegs()
	l.add(uuid.New(), 700, "")
	l.plug(uuid.New(), "")
	if l.plugged != 700 || l.sum() != 0 {
		t.Fatalf("plugged %d sum %d", l.plugged, l.sum())
	}
	l = newLegs()
	l.add(uuid.New(), -40, "")
	l.plug(uuid.New(), "")
	if l.plugged != 40 || l.sum() != 0 {
		t.Fatalf("plugged %d sum %d", l.plugged, l.sum())
	}
}

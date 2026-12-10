package metrics

import (
	"strings"
	"testing"
)

func TestWriteTextFormat(t *testing.T) {
	r := New()
	c := r.Counter("pos_x_total", "Things.", "route", "status")
	c.Inc("GET /a", "2xx")
	c.Inc("GET /a", "2xx")
	c.Inc(`GET /"b"`, "5xx")
	h := r.Histogram("pos_t_seconds", "Time.", []float64{0.1, 1}, "route")
	h.Observe(0.05, "r")
	h.Observe(0.5, "r")
	h.Observe(5, "r")
	r.Gauge("pos_g", "Gauge.", func() float64 { return 7 })

	var b strings.Builder
	if err := r.Write(&b); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	for _, want := range []string{
		"# TYPE pos_x_total counter",
		`pos_x_total{route="GET /a",status="2xx"} 2`,
		`pos_x_total{route="GET /\"b\"",status="5xx"} 1`,
		`pos_t_seconds_bucket{route="r",le="0.1"} 1`,
		`pos_t_seconds_bucket{route="r",le="1"} 2`,
		`pos_t_seconds_bucket{route="r",le="+Inf"} 3`,
		`pos_t_seconds_count{route="r"} 3`,
		"pos_g 7",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestWrongLabelCountPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("want a panic: a wrong label count is a programming error")
		}
	}()
	New().Counter("pos_y_total", "Y.", "a").Inc()
}

func TestSeriesAreCapped(t *testing.T) {
	r := New()
	c := r.Counter("pos_cap_total", "Capped.", "k")
	for i := 0; i < MaxSeries+500; i++ {
		c.Inc("v" + strings.Repeat("x", i%7) + string(rune('a'+i%26)) + strings.Repeat("y", i/26))
	}
	var b strings.Builder
	if err := r.Write(&b); err != nil {
		t.Fatal(err)
	}
	lines := strings.Count(b.String(), "pos_cap_total{")
	if lines != MaxSeries+1 {
		t.Fatalf("%d series, want the cap %d plus overflow", lines, MaxSeries)
	}
	if !strings.Contains(b.String(), `pos_cap_total{k="overflow"}`) {
		t.Fatal("no overflow series")
	}
}

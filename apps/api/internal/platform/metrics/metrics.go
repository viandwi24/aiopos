// Package metrics is a small Prometheus text-format registry, standard library only
// (docs/engineering/observability.md section 3). It has counters, histograms and gauges read at
// scrape time. Labels must be low-cardinality: route patterns, outcome names and error codes,
// never ids, phone numbers or free text (docs/architecture/security.md section 4).
package metrics

import (
	"fmt"
	"io"
	"math"
	"sort"
	"strings"
	"sync"
)

// DefaultBuckets are request latency buckets in seconds. 0.5 is the p95 alert line of
// observability.md; 3 is the QRIS creation line.
var DefaultBuckets = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}

type family struct {
	name, help, kind string
	labels           []string
	buckets          []float64 // histograms only
	mu               sync.Mutex
	counts           map[string]*series
	gauge            func() float64 // gauges only
}

type series struct {
	values []string
	n      float64  // counter value, histogram sum
	count  uint64   // histogram observations
	bucket []uint64 // histogram cumulative-on-render buckets (per bucket, not cumulative)
}

// Registry holds the families and renders them. The zero value is not usable; call New.
type Registry struct {
	mu       sync.Mutex
	families []*family
}

// New returns an empty registry.
func New() *Registry { return &Registry{} }

func (r *Registry) add(f *family) *family {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, o := range r.families {
		if o.name == f.name {
			panic("metrics: duplicate " + f.name)
		}
	}
	f.counts = map[string]*series{}
	r.families = append(r.families, f)
	return f
}

// Counter is a value that only goes up.
type Counter struct{ f *family }

// MaxSeries is the most label combinations one family keeps (plus one "overflow" series).
const MaxSeries = 1000

// Counter registers a counter with the given label names.
func (r *Registry) Counter(name, help string, labels ...string) *Counter {
	return &Counter{r.add(&family{name: name, help: help, kind: "counter", labels: labels})}
}

// Inc adds one. The values are the label values, in the order the labels were declared.
func (c *Counter) Inc(values ...string) { c.Add(1, values...) }

// Add adds n (n >= 0).
func (c *Counter) Add(n float64, values ...string) {
	if n < 0 {
		return
	}
	s := c.f.get(values)
	c.f.mu.Lock()
	s.n += n
	c.f.mu.Unlock()
}

// Histogram counts observations into buckets.
type Histogram struct{ f *family }

// Histogram registers a histogram; nil buckets mean DefaultBuckets.
func (r *Registry) Histogram(name, help string, buckets []float64, labels ...string) *Histogram {
	if buckets == nil {
		buckets = DefaultBuckets
	}
	return &Histogram{r.add(&family{name: name, help: help, kind: "histogram", labels: labels, buckets: buckets})}
}

// Observe records one value.
func (h *Histogram) Observe(v float64, values ...string) {
	s := h.f.get(values)
	h.f.mu.Lock()
	s.n += v
	s.count++
	for i, b := range h.f.buckets {
		if v <= b {
			s.bucket[i]++
			break
		}
	}
	h.f.mu.Unlock()
}

// Gauge registers a value read at scrape time. read must be fast and must not panic.
func (r *Registry) Gauge(name, help string, read func() float64) {
	r.add(&family{name: name, help: help, kind: "gauge", gauge: read})
}

func (f *family) get(values []string) *series {
	if len(values) != len(f.labels) {
		panic(fmt.Sprintf("metrics: %s wants %d label values, got %d", f.name, len(f.labels), len(values)))
	}
	key := strings.Join(values, "\x00")
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.counts[key]
	if !ok {
		// A family never grows past MaxSeries: a label value that comes from outside cannot fill memory or make
		// /metrics too big to scrape. New combinations beyond the cap fall into one "overflow" series.
		if len(f.counts) >= MaxSeries {
			values = make([]string, len(f.labels))
			for i := range values {
				values[i] = "overflow"
			}
			key = strings.Join(values, "\x00")
			if s, ok = f.counts[key]; ok {
				return s
			}
		}
		s = &series{values: append([]string(nil), values...)}
		if f.kind == "histogram" {
			s.bucket = make([]uint64, len(f.buckets))
		}
		f.counts[key] = s
	}
	return s
}

// Write renders every family in Prometheus text exposition format 0.0.4.
func (r *Registry) Write(w io.Writer) error {
	r.mu.Lock()
	fams := append([]*family(nil), r.families...)
	r.mu.Unlock()
	sort.Slice(fams, func(i, j int) bool { return fams[i].name < fams[j].name })
	var b strings.Builder
	for _, f := range fams {
		fmt.Fprintf(&b, "# HELP %s %s\n# TYPE %s %s\n", f.name, escHelp(f.help), f.name, f.kind)
		if f.kind == "gauge" {
			fmt.Fprintf(&b, "%s %s\n", f.name, num(f.gauge()))
			continue
		}
		f.mu.Lock()
		keys := make([]string, 0, len(f.counts))
		for k := range f.counts {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			s := f.counts[k]
			if f.kind == "counter" {
				fmt.Fprintf(&b, "%s%s %s\n", f.name, labelText(f.labels, s.values, "", ""), num(s.n))
				continue
			}
			cum := uint64(0)
			for i, ub := range f.buckets {
				cum += s.bucket[i]
				fmt.Fprintf(&b, "%s_bucket%s %d\n", f.name, labelText(f.labels, s.values, "le", num(ub)), cum)
			}
			fmt.Fprintf(&b, "%s_bucket%s %d\n", f.name, labelText(f.labels, s.values, "le", "+Inf"), s.count)
			fmt.Fprintf(&b, "%s_sum%s %s\n%s_count%s %d\n", f.name, labelText(f.labels, s.values, "", ""), num(s.n), f.name, labelText(f.labels, s.values, "", ""), s.count)
		}
		f.mu.Unlock()
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func labelText(names, values []string, extraName, extraValue string) string {
	if len(names) == 0 && extraName == "" {
		return ""
	}
	parts := make([]string, 0, len(names)+1)
	for i, n := range names {
		parts = append(parts, n+`="`+escLabel(values[i])+`"`)
	}
	if extraName != "" {
		parts = append(parts, extraName+`="`+extraValue+`"`)
	}
	return "{" + strings.Join(parts, ",") + "}"
}

func num(v float64) string {
	switch {
	case math.IsInf(v, 1):
		return "+Inf"
	case math.IsNaN(v):
		return "NaN"
	}
	return fmt.Sprintf("%g", v)
}

func escLabel(s string) string {
	return strings.NewReplacer(`\`, `\\`, "\n", `\n`, `"`, `\"`).Replace(s)
}

func escHelp(s string) string { return strings.NewReplacer(`\`, `\\`, "\n", `\n`).Replace(s) }

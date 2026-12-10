package invoiceai

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"reflect"
	"testing"
	"time"
)

func doc(s string) Document {
	h := sha256.Sum256([]byte(s))
	return Document{ContentType: TypeJPEG, Data: []byte(s), SHA256: hex.EncodeToString(h[:])}
}

func TestMockIsDeterministicAndUsesTheBusinessNames(t *testing.T) {
	hints := Hints{
		Suppliers: []string{"CV Kopi Jaya", "UD Sentosa"},
		Items:     []string{"Kopi susu - Regular", "Teh tarik", "Roti bakar", "Mie goreng", "Es jeruk"},
		Today:     time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC),
	}
	a, err := Mock{}.Extract(context.Background(), doc("a"), hints)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := Mock{}.Extract(context.Background(), doc("a"), hints)
	if !reflect.DeepEqual(a, b) {
		t.Fatalf("same file, different draft:\n%+v\n%+v", a, b)
	}
	if a.SupplierName != "CV Kopi Jaya" && a.SupplierName != "UD Sentosa" {
		t.Fatalf("supplier %q is not one of the business's", a.SupplierName)
	}
	if len(a.Lines) < 3 || a.InvoiceNo == "" || a.InvoiceDate == "" {
		t.Fatalf("draft %+v", a)
	}
	for _, l := range a.Lines {
		if l.Name == "" || l.Qty == "" || l.UnitCost <= 0 || l.UnitCost%500 != 0 {
			t.Fatalf("line %+v", l)
		}
	}
	// Different files give different drafts (over a handful, at least two differ).
	seen := map[string]bool{}
	for _, s := range []string{"a", "b", "c", "d", "e"} {
		d, _ := Mock{}.Extract(context.Background(), doc(s), hints)
		seen[d.InvoiceNo] = true
	}
	if len(seen) < 2 {
		t.Fatalf("every file gave the same draft: %v", seen)
	}
}

func TestMockWithoutNamesUsesLabelledSamples(t *testing.T) {
	d, err := Mock{}.Extract(context.Background(), doc("kosong"), Hints{})
	if err != nil || len(d.Lines) == 0 || d.InvoiceDate != "" {
		t.Fatalf("%+v %v", d, err)
	}
}

func TestMockRefusesAnUnhashedDocumentAndACancelledContext(t *testing.T) {
	if _, err := (Mock{}).Extract(context.Background(), Document{Data: []byte("x")}, Hints{}); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("no hash: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := (Mock{}).Extract(ctx, doc("a"), Hints{}); err == nil {
		t.Fatal("cancelled context accepted")
	}
}

func TestNewAndNone(t *testing.T) {
	for code, want := range map[string]string{"mock": "mock", "MOCK": "mock", "none": "none", "": "none"} {
		p, err := New(code)
		if err != nil || p.Code() != want {
			t.Fatalf("New(%q) = %v, %v", code, p, err)
		}
	}
	if _, err := New("acme"); err == nil {
		t.Fatal("unknown provider accepted")
	}
	if _, err := (None{}).Extract(context.Background(), doc("a"), Hints{}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("none: %v", err)
	}
}

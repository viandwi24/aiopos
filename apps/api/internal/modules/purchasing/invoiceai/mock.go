package invoiceai

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math/rand/v2"
	"strings"
	"time"
)

// Mock is the test reader ("Mode uji (tiruan)"). It reads nothing: the draft it returns is a pure function of the
// SHA-256 of the document and of the names the business already has, so the same file always gives the same draft
// and a tester can try the whole flow with any photo or PDF. It is refused in production by config.
type Mock struct{}

// Code implements Provider.
func (Mock) Code() string { return CodeMock }

// Sample names used when the business has no supplier or no item yet. They are plainly made up.
var (
	sampleSuppliers = []string{"CV Sumber Rejeki (contoh)", "UD Maju Jaya (contoh)", "PT Tirta Makmur (contoh)", "Toko Grosir Berkah (contoh)"}
	sampleItems     = []string{"Gula pasir 1 kg (contoh)", "Minyak goreng 2 liter (contoh)", "Beras premium 5 kg (contoh)", "Kopi bubuk 250 g (contoh)", "Teh celup isi 25 (contoh)", "Susu kental manis (contoh)"}
	sampleUnits     = []string{"pcs", "dus", "kg", "pak"}
	quantities      = []string{"1", "2", "3", "5", "6", "10", "12", "24"}
)

// Extract implements Provider.
func (Mock) Extract(ctx context.Context, doc Document, hints Hints) (Draft, error) {
	if err := ctx.Err(); err != nil {
		return Draft{}, err
	}
	raw, err := hex.DecodeString(doc.SHA256)
	if err != nil || len(raw) < 16 {
		return Draft{}, fmt.Errorf("invoiceai mock: document hash: %w", ErrUnreadable)
	}
	r := rand.New(rand.NewPCG(binary.BigEndian.Uint64(raw[:8]), binary.BigEndian.Uint64(raw[8:16])))

	d := Draft{}
	if len(hints.Suppliers) > 0 {
		d.SupplierName = hints.Suppliers[r.IntN(len(hints.Suppliers))]
	} else {
		d.SupplierName = sampleSuppliers[r.IntN(len(sampleSuppliers))]
	}
	d.InvoiceNo = fmt.Sprintf("INV/%02d/%05d", 1+r.IntN(12), 1+r.IntN(99999))
	if !hints.Today.IsZero() {
		d.InvoiceDate = hints.Today.AddDate(0, 0, -r.IntN(10)).Format(time.DateOnly)
	}

	pool := hints.Items
	if len(pool) == 0 {
		pool = sampleItems
	}
	n := 3 + r.IntN(4) // three to six lines
	if n > len(pool) {
		n = len(pool)
	}
	for _, idx := range r.Perm(len(pool))[:n] {
		name := pool[idx]
		// Real invoices rarely spell an item like the catalogue does: vary the case and spacing a little, so the
		// suggestion step has something to match.
		switch r.IntN(3) {
		case 1:
			name = strings.ToUpper(name)
		case 2:
			name = strings.ToLower(name) + " "
		}
		d.Lines = append(d.Lines, Line{
			Name:     strings.TrimSpace(name),
			Qty:      quantities[r.IntN(len(quantities))],
			Unit:     sampleUnits[r.IntN(len(sampleUnits))],
			UnitCost: 500 * int64(2+r.IntN(240)), // Rp1.000 to Rp120.500, in steps of Rp500
		})
	}
	// One file in three carries a line nothing in the catalogue matches, so a tester meets the "belum dipetakan" step.
	if r.IntN(3) == 0 {
		d.Lines = append(d.Lines, Line{Name: "Biaya kirim (contoh)", Qty: "1", Unit: "ls", UnitCost: 500 * int64(10+r.IntN(40))})
	}
	return d, nil
}

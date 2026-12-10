package sales

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"pos/api/internal/core/sales/api"
	"pos/api/internal/platform/apperr"
)

// Limits keep one mutation small and the integer maths of core/sales/money far from overflow:
// with a subtotal under maxSubtotal, Allocate's total*weight stays below 2^63.
const (
	maxLines       = 500
	maxPayments    = 10
	maxMoney       = 2_000_000_000 // rupiah, for one price, one payment, the subtotal
	maxQtyMilli    = 10_000_000    // 10,000 units
	maxTextLen     = 200
	maxNoteLen     = 1000
	maxModifierLen = 64 << 10
)

// payload is the order.complete payload of docs/specs/sales.md: the order as paid, its lines (only
// the active ones), its discounts and its payments, in the column names of the tables. The totals
// in it are a claim; the server recomputes them.
//
// Discounts nil means an app from before CORE-12 that sent only the amounts on the lines; the
// server then takes those amounts as claimed and flags the sale (discount_unverified). A list,
// even empty, is the source of truth: the amounts on the lines are then only a claim.
type payload struct {
	Order     orderIn       `json:"order"`
	Lines     []lineIn      `json:"lines"`
	Discounts *[]discountIn `json:"discounts"`
	Payments  []paymentIn   `json:"payments"`
}

// discountIn is one row of order_discounts as the device made it: on a line (order_line_id) or on
// the whole order (no line). Amount is the device's claim; the server computes its own.
type discountIn struct {
	ID          uuid.UUID  `json:"id"`
	OrderID     uuid.UUID  `json:"order_id"`
	OrderLineID *uuid.UUID `json:"order_line_id"`
	Kind        string     `json:"kind"`  // percent (value in basis points) or amount (rupiah)
	Value       int64      `json:"value"` // 1..10000 for percent, 1..maxMoney for amount
	Amount      int64      `json:"amount"`
	Reason      *string    `json:"reason"`
	CreatedBy   *uuid.UUID `json:"created_by"`
	CreatedAt   time.Time  `json:"created_at"`

	line int // index of the line in payload.Lines, -1 for the order discount; set by parse
}

type orderIn struct {
	ID                 uuid.UUID  `json:"id"`
	BusinessID         uuid.UUID  `json:"business_id"`
	OutletID           uuid.UUID  `json:"outlet_id"`
	DeviceID           uuid.UUID  `json:"device_id"`
	ShiftID            *uuid.UUID `json:"shift_id"`
	Number             string     `json:"number"`
	Channel            string     `json:"channel"`
	OrderType          *string    `json:"order_type"`
	Label              *string    `json:"label"`
	TaxRateBP          int64      `json:"tax_rate_bp"`
	TaxInclusive       bool       `json:"tax_inclusive"`
	TaxIncludesService bool       `json:"tax_includes_service"`
	ServiceChargeBP    int64      `json:"service_charge_bp"`
	RoundingMode       string     `json:"rounding_mode"`
	RoundingUnit       int64      `json:"rounding_unit"`
	ServiceOrderTypes  []string   `json:"service_order_types"` // optional: the settings the cart used
	// Taxes and Fees are the copy of several taxes and extra fees the cart used (PAR-16); absent for one tax, no fee.
	Taxes              []taxSnap  `json:"taxes,omitempty"`
	Fees               []feeSnap  `json:"fees,omitempty"`
	Subtotal           int64      `json:"subtotal"`
	DiscountTotal      int64      `json:"discount_total"`
	ServiceChargeTotal int64      `json:"service_charge_total"`
	TaxTotal           int64      `json:"tax_total"`
	FeeTotal           int64      `json:"fee_total"` // extra fees (PAR-16); 0 when absent
	Rounding           int64      `json:"rounding"`
	Total              int64      `json:"total"`
	CreatedBy          uuid.UUID  `json:"created_by"`
	CreatedAt          time.Time  `json:"created_at"`
	ClosedAt           *time.Time `json:"closed_at"`
	// CustomerID links the sale to a customer (CORE-30); required with a kasbon payment (CORE-20).
	CustomerID *uuid.UUID `json:"customer_id"`

	// roundingAdjust is the stored share of a split child (orders.rounding_adjust, CORE-15), set by
	// the server from the open bill being paid; never read from the device.
	roundingAdjust int64
}

type lineIn struct {
	ID                 uuid.UUID       `json:"id"`
	OrderID            uuid.UUID       `json:"order_id"`
	VariantID          uuid.UUID       `json:"variant_id"`
	CategoryID         *uuid.UUID      `json:"category_id"`
	ProductName        string          `json:"product_name"`
	VariantName        string          `json:"variant_name"`
	Qty                json.Number     `json:"qty"`
	UnitPrice          int64           `json:"unit_price"`
	Modifiers          json.RawMessage `json:"modifiers"`
	ModifiersTotal     int64           `json:"modifiers_total"`
	Gross              int64           `json:"gross"`
	LineDiscount       int64           `json:"line_discount"`
	OrderDiscountAlloc int64           `json:"order_discount_alloc"`
	Net                int64           `json:"net"`
	TaxExempt          bool            `json:"tax_exempt"`
	FeeFlag            bool            `json:"fee_flag"` // the product's fee flag when sold (PAR-16)
	Note               string          `json:"note"`
	Status             string          `json:"status"`
	CreatedAt          time.Time       `json:"created_at"`

	qtyMilli int64 // set by validate
}

type paymentIn struct {
	ID         uuid.UUID `json:"id"`
	OrderID    uuid.UUID `json:"order_id"`
	MethodCode string    `json:"method_code"`
	Status     string    `json:"status"`
	Amount     int64     `json:"amount"`
	Tendered   *int64    `json:"tendered"`   // cash only
	ChangeDue  *int64    `json:"change_due"` // cash only
	Reference  *string   `json:"reference"`  // optional, non-cash (card slip, transfer note)
	CreatedAt  time.Time `json:"created_at"`
	DueDate    *string   `json:"due_date"` // kasbon only (CORE-20): YYYY-MM-DD; the kasbon id is the payment id
	// IntentID: QRIS only (CORE-17), the payment intent the server saw paid (qris.go).
	IntentID *uuid.UUID `json:"intent_id"`

	providerCode string // set by claimQRIS
}

const (
	maxReasonLen    = 200
	maxReferenceLen = 100
	methodCash      = "cash" // the one cash method; payments.method_code = 'cash' is what the drawer counts
)

func invalid(format string, args ...any) *apperr.Error {
	return apperr.New(apperr.KindUnprocessable, api.RejectInvalidPayload, "Isi penjualan tidak valid").WithDetail(format, args...)
}

func reject(code, title, format string, args ...any) *apperr.Error {
	return apperr.New(apperr.KindUnprocessable, code, title).WithDetail(format, args...)
}

// parse reads and checks the payload without touching the database. d is who pushed: a sale is
// always stored under the business, outlet and device of the token, and a payload that names
// others is refused, not corrected.
func parse(raw json.RawMessage, deviceBusiness, deviceOutlet, deviceID uuid.UUID) (*payload, error) {
	var p payload
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, invalid("Payload bukan JSON order.complete yang benar.")
	}
	o := &p.Order
	if o.ID == uuid.Nil {
		return nil, invalid("order.id wajib.")
	}
	if (o.BusinessID != uuid.Nil && o.BusinessID != deviceBusiness) ||
		(o.OutletID != uuid.Nil && o.OutletID != deviceOutlet) ||
		(o.DeviceID != uuid.Nil && o.DeviceID != deviceID) {
		return nil, reject(api.RejectWrongBusiness, "Penjualan bukan milik perangkat ini",
			"Usaha, outlet, atau perangkat di payload berbeda dari perangkat yang mengirim.")
	}
	o.Number = strings.TrimSpace(o.Number)
	if o.Number == "" || utf8.RuneCountInString(o.Number) > 40 {
		return nil, invalid("order.number wajib dan paling panjang 40 karakter.")
	}
	if o.Channel == "" {
		o.Channel = "pos"
	}
	if o.Channel != "pos" && o.Channel != "kiosk" && o.Channel != "qr" && o.Channel != "online" {
		return nil, invalid("order.channel tidak dikenal.")
	}
	if o.OrderType != nil {
		switch *o.OrderType {
		case "dine_in", "takeaway", "delivery":
		default:
			return nil, invalid("order.order_type tidak dikenal.")
		}
	}
	if o.Label != nil && utf8.RuneCountInString(*o.Label) > maxTextLen {
		return nil, invalid("order.label terlalu panjang.")
	}
	if o.TaxRateBP < 0 || o.TaxRateBP > 10000 || o.ServiceChargeBP < 0 || o.ServiceChargeBP > 10000 {
		return nil, invalid("Tarif pajak dan biaya layanan harus 0 sampai 10000 poin dasar.")
	}
	if msg := (charges{Taxes: o.Taxes, Fees: o.Fees}).validate(); msg != "" {
		return nil, invalid("%s", msg)
	}
	switch o.RoundingMode {
	case "", "none", "down", "up", "nearest":
	default:
		return nil, invalid("order.rounding_mode tidak dikenal.")
	}
	if o.RoundingMode == "" {
		o.RoundingMode = "none"
	}
	if o.RoundingUnit < 0 || o.RoundingUnit > 1_000_000 {
		return nil, invalid("order.rounding_unit di luar batas.")
	}
	if o.CreatedAt.IsZero() {
		return nil, invalid("order.created_at wajib.")
	}

	if len(p.Lines) == 0 {
		return nil, reject(api.RejectNoLines, "Penjualan tanpa baris", "order.complete harus punya minimal satu baris.")
	}
	if len(p.Lines) > maxLines {
		return nil, invalid("Paling banyak %d baris.", maxLines)
	}
	var gross int64
	for i := range p.Lines {
		l := &p.Lines[i]
		if err := l.validate(o.ID); err != nil {
			return nil, fmt.Errorf("line %d: %w", i, err)
		}
		gross += (l.UnitPrice + l.ModifiersTotal) * l.qtyMilli / 1000
		if gross > maxMoney {
			return nil, reject(api.RejectAmountTooLarge, "Nilai penjualan terlalu besar", "Subtotal melewati Rp%d.", maxMoney)
		}
	}

	if p.Discounts != nil {
		if err := parseDiscounts(&p); err != nil {
			return nil, err
		}
	}

	if len(p.Payments) == 0 {
		return nil, reject(api.RejectNoPayments, "Penjualan tanpa pembayaran", "order.complete harus punya minimal satu pembayaran.")
	}
	if len(p.Payments) > maxPayments {
		return nil, invalid("Paling banyak %d pembayaran.", maxPayments)
	}
	for i := range p.Payments {
		if err := p.Payments[i].validate(o.ID); err != nil {
			return nil, fmt.Errorf("payment %d: %w", i, err)
		}
	}
	return &p, nil
}

func (l *lineIn) validate(orderID uuid.UUID) error {
	if l.ID == uuid.Nil || l.VariantID == uuid.Nil {
		return invalid("Baris wajib punya id dan variant_id.")
	}
	if l.OrderID != uuid.Nil && l.OrderID != orderID {
		return invalid("Baris menunjuk pesanan lain.")
	}
	if l.Status != "" && l.Status != "active" {
		return invalid("Hanya baris aktif yang dikirim.")
	}
	if strings.TrimSpace(l.ProductName) == "" || utf8.RuneCountInString(l.ProductName) > maxTextLen || utf8.RuneCountInString(l.VariantName) > maxTextLen {
		return invalid("Nama produk wajib dan paling panjang %d karakter.", maxTextLen)
	}
	if utf8.RuneCountInString(l.Note) > maxNoteLen {
		return invalid("Catatan baris terlalu panjang.")
	}
	milli, ok := parseMilli(l.Qty.String())
	if !ok || milli <= 0 || milli > maxQtyMilli {
		return reject(api.RejectQuantityInvalid, "Jumlah tidak valid", "Jumlah harus lebih dari 0, tiga angka desimal paling banyak, dan paling banyak %d.", maxQtyMilli/1000)
	}
	l.qtyMilli = milli
	if l.UnitPrice < 0 || l.UnitPrice > maxMoney || l.ModifiersTotal < 0 || l.ModifiersTotal > maxMoney {
		return invalid("Harga di luar batas.")
	}
	if l.LineDiscount < 0 || l.OrderDiscountAlloc < 0 || l.Gross < 0 || l.Net < 0 {
		return invalid("Nilai baris tidak boleh negatif.")
	}
	if len(l.Modifiers) == 0 || string(l.Modifiers) == "null" {
		l.Modifiers = json.RawMessage("[]")
	}
	var mods []json.RawMessage
	if len(l.Modifiers) > maxModifierLen || json.Unmarshal(l.Modifiers, &mods) != nil {
		return invalid("modifiers harus berupa daftar.")
	}
	return nil
}

func (p *paymentIn) validate(orderID uuid.UUID) error {
	if p.ID == uuid.Nil {
		return invalid("Pembayaran wajib punya id.")
	}
	if p.OrderID != uuid.Nil && p.OrderID != orderID {
		return reject(api.RejectPaymentForeignID, "Pembayaran untuk pesanan lain", "Pembayaran menunjuk pesanan yang berbeda.")
	}
	if p.Status != "" && p.Status != "captured" {
		return invalid("Hanya pembayaran berstatus captured yang dikirim.")
	}
	if p.MethodCode == "" || len(p.MethodCode) > 32 {
		return invalid("method_code wajib.")
	}
	if p.Amount <= 0 || p.Amount > maxMoney {
		return invalid("Nominal pembayaran di luar batas.")
	}
	if p.Reference != nil {
		r := strings.TrimSpace(*p.Reference)
		if utf8.RuneCountInString(r) > maxReferenceLen {
			return invalid("Nomor referensi paling panjang %d karakter.", maxReferenceLen)
		}
		if r == "" {
			p.Reference = nil
		} else {
			p.Reference = &r
		}
	}
	if p.MethodCode == methodCash {
		if p.Tendered == nil || p.ChangeDue == nil || *p.Tendered < 0 || *p.ChangeDue < 0 || *p.Tendered > maxMoney || *p.ChangeDue > maxMoney {
			return invalid("Pembayaran tunai wajib punya tendered dan change_due yang tidak negatif.")
		}
		return nil
	}
	// Change exists only for cash (CORE-19 rule 2): checked once the method is known (complete).
	return nil
}

// parseDiscounts checks the discount rows: each on a line of this sale or on the order, at most one
// per line and one for the order (CORE-12 rule 1), with a value the money engine accepts.
func parseDiscounts(p *payload) error {
	ds := *p.Discounts
	if len(ds) > len(p.Lines)+1 {
		return invalid("Terlalu banyak diskon.")
	}
	lineAt := make(map[uuid.UUID]int, len(p.Lines))
	for i, l := range p.Lines {
		lineAt[l.ID] = i
	}
	used := map[int]bool{}
	for i := range ds {
		d := &ds[i]
		if d.ID == uuid.Nil {
			return invalid("Diskon wajib punya id.")
		}
		if d.OrderID != uuid.Nil && d.OrderID != p.Order.ID {
			return invalid("Diskon menunjuk pesanan lain.")
		}
		d.line = -1
		if d.OrderLineID != nil && *d.OrderLineID != uuid.Nil {
			at, ok := lineAt[*d.OrderLineID]
			if !ok {
				return invalid("Diskon menunjuk baris yang tidak ada di penjualan ini.")
			}
			d.line = at
		}
		if used[d.line] {
			return invalid("Paling banyak satu diskon per baris dan satu untuk pesanan.")
		}
		used[d.line] = true
		switch d.Kind {
		case "percent":
			if d.Value < 1 || d.Value > 10000 {
				return invalid("Diskon persen harus 1 sampai 10000 poin dasar.")
			}
		case "amount":
			if d.Value < 1 || d.Value > maxMoney {
				return invalid("Diskon nominal di luar batas.")
			}
		default:
			return invalid("Jenis diskon harus percent atau amount.")
		}
		if d.Amount < 0 || d.Amount > maxMoney {
			return invalid("Nilai diskon di luar batas.")
		}
		if d.Reason != nil {
			r := strings.TrimSpace(*d.Reason)
			if utf8.RuneCountInString(r) > maxReasonLen {
				return invalid("Alasan diskon paling panjang %d karakter.", maxReasonLen)
			}
			d.Reason = &r
		}
		if d.CreatedAt.IsZero() {
			d.CreatedAt = p.Order.CreatedAt
		}
	}
	return nil
}

// parseMilli reads a decimal quantity such as "2", "0.5" or "1.250" as thousandths, exactly: no
// floating point, at most three decimals, no sign, no exponent.
func parseMilli(s string) (int64, bool) {
	whole, frac, _ := strings.Cut(s, ".")
	if whole == "" || len(whole) > 9 || len(frac) > 3 {
		return 0, false
	}
	var n int64
	for _, r := range whole + frac {
		if r < '0' || r > '9' {
			return 0, false
		}
		n = n*10 + int64(r-'0')
	}
	for i := len(frac); i < 3; i++ {
		n *= 10
	}
	return n, true
}

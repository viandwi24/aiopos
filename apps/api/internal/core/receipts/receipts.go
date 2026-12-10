// Package receipts serves digital receipt links (CORE-22, docs/specs/receipts.md): the device makes a
// random token when an order is paid (mutation receipt.link), and anyone holding the link reads the
// receipt without signing in. Only the hash of a token is stored.
package receipts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/receipts/api"
	"pos/api/internal/core/receipts/store"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/tenant"
)

// Service implements api.Service.
type Service struct {
	runner   *tenant.Runner
	now      func() time.Time
	validity int // months
	// lineNotes adds text rows under receipt lines (a module's: bundle contents); nil adds nothing.
	lineNotes LineNotes
}

// LineNotes returns extra text rows per order line id for an order's receipt. A module provides it
// (bundles.ReceiptNotes); this package does not import modules.
type LineNotes func(ctx context.Context, tx pgx.Tx, businessID, orderID uuid.UUID) (map[uuid.UUID][]string, error)

// WithLineNotes sets the provider of extra receipt rows per line and returns the service.
func (s *Service) WithLineNotes(f LineNotes) *Service {
	s.lineNotes = f
	return s
}

var _ api.Service = (*Service)(nil)

// New returns the service. validityMonths <= 0 means api.DefaultValidity; now nil means time.Now.
func New(runner *tenant.Runner, validityMonths int, now func() time.Time) *Service {
	if validityMonths <= 0 {
		validityMonths = api.DefaultValidity
	}
	if now == nil {
		now = time.Now
	}
	return &Service{runner: runner, now: now, validity: validityMonths}
}

// paidStatuses are the orders a link may point to: paid, and what a paid order can become. Not
// voided: only an open (unpaid) bill is voided (sales/void.go), so a voided order never had a
// receipt. Not split either: a split parent closes without payment; each paid child is its own order.
var paidStatuses = map[string]bool{"paid": true, "partially_refunded": true, "refunded": true}

// Public implements api.Service.
func (s *Service) Public(ctx context.Context, token string) (api.Receipt, error) {
	if !api.ParseToken(token) {
		return api.Receipt{}, api.ErrNotFound
	}
	hash := api.HashToken(token)

	var link store.FindLinkRow
	err := s.runner.LookupTx(ctx, tenant.Lookup{ReceiptTokenHash: hash}, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		link, err = store.New(tx).FindLink(ctx, hash)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return api.Receipt{}, api.ErrNotFound
	}
	if err != nil {
		return api.Receipt{}, fmt.Errorf("find receipt link: %w", err)
	}

	var out api.Receipt
	err = s.runner.ReadTx(ctx, link.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		out, err = s.read(ctx, tx, link.BusinessID, link.OrderID)
		return err
	})
	return out, err
}

func (s *Service) read(ctx context.Context, tx pgx.Tx, businessID, orderID uuid.UUID) (api.Receipt, error) {
	q := store.New(tx)
	h, err := q.ReceiptHeader(ctx, store.ReceiptHeaderParams{BusinessID: businessID, OrderID: orderID})
	if errors.Is(err, pgx.ErrNoRows) {
		return api.Receipt{}, api.ErrNotFound
	}
	if err != nil {
		return api.Receipt{}, fmt.Errorf("receipt header: %w", err)
	}
	if !paidStatuses[h.Status] || h.ClosedAt == nil {
		return api.Receipt{}, api.ErrNotFound
	}
	closed := h.ClosedAt.UTC()
	expires := closed.AddDate(0, s.validity, 0)
	if s.now().After(expires) {
		return api.Receipt{}, api.ErrExpired
	}

	r := api.Receipt{
		BusinessName: h.BusinessName, OutletName: h.OutletName, Number: h.Number, Status: h.Status,
		ClosedAt: closed, ExpiresAt: expires, TimeZone: h.Timezone, ShowLogo: h.ReceiptShowLogo, BusinessID: businessID,
		Subtotal: h.Subtotal, DiscountTotal: h.DiscountTotal, ServiceChargeTotal: h.ServiceChargeTotal,
		TaxTotal: h.TaxTotal, Rounding: h.Rounding, Total: h.Total, RefundedTotal: h.RefundedTotal,
		Footer: h.ReceiptFooter, Lines: []api.Line{}, Payments: []api.Payment{},
	}
	if h.ReceiptNumberPrefix != "" {
		r.NumberPrefix = h.ReceiptNumberPrefix
	}
	if h.ReceiptShowSequence {
		r.Sequence = SequenceOf(h.Number)
	}
	if h.TaxTotal != 0 && !h.ReceiptHideTaxPercent && h.TaxRateBp > 0 {
		r.TaxPercent = percentText(int64(h.TaxRateBp))
	}
	r.Taxes, r.Fees = chargeRows(h.Charges)
	// Only a business that switched reviews on gets the field; otherwise the answer is what it always was.
	if on, err := q.ReviewsEnabled(ctx, businessID); err != nil {
		return api.Receipt{}, fmt.Errorf("reviews enabled: %w", err)
	} else if on {
		done, err := q.ReviewExists(ctx, store.ReviewExistsParams{BusinessID: businessID, OrderID: orderID})
		if err != nil {
			return api.Receipt{}, fmt.Errorf("review exists: %w", err)
		}
		r.Review = &api.ReviewState{Submitted: done}
	}
	if h.LogoFileID.Valid {
		id := h.LogoFileID.UUID
		r.LogoFileID = &id
	}
	if h.ReceiptShowAddress && h.OutletAddress.Valid && h.OutletAddress.String != "" {
		addr := h.OutletAddress.String
		r.OutletAddress = &addr
	}
	if h.ReceiptShowCashier && h.CashierName != "" {
		name := h.CashierName
		r.CashierName = &name
	}

	lines, err := q.ReceiptLines(ctx, store.ReceiptLinesParams{BusinessID: businessID, OrderID: orderID})
	if err != nil {
		return api.Receipt{}, fmt.Errorf("receipt lines: %w", err)
	}
	var notes map[uuid.UUID][]string
	if s.lineNotes != nil {
		if notes, err = s.lineNotes(ctx, tx, businessID, orderID); err != nil {
			return api.Receipt{}, fmt.Errorf("receipt line notes: %w", err)
		}
	}
	for _, l := range lines {
		name := l.ProductName
		if l.VariantName != "" {
			name += " " + l.VariantName
		}
		r.Lines = append(r.Lines, api.Line{
			Name: name, Qty: trimQty(l.Qty), UnitPrice: l.UnitPrice + l.ModifiersTotal, Amount: l.Gross,
			Modifiers: append(modifierNames(l.Modifiers), notes[l.ID]...),
		})
	}

	if h.ReceiptShowTotalQty {
		milli := int64(0)
		for _, l := range lines {
			milli += qtyMilli(l.Qty)
		}
		r.TotalQty = milliText(milli)
	}

	pays, err := q.ReceiptPayments(ctx, store.ReceiptPaymentsParams{BusinessID: businessID, OrderID: uuid.NullUUID{UUID: orderID, Valid: true}})
	if err != nil {
		return api.Receipt{}, fmt.Errorf("receipt payments: %w", err)
	}
	for _, p := range pays {
		r.Payments = append(r.Payments, api.Payment{Method: p.MethodName, Amount: p.Amount})
		r.Change += p.ChangeDue
	}
	return r, nil
}

// trimQty turns numeric(12,3) text into the shortest form: "2.000" -> "2", "1.500" -> "1.5".
func trimQty(q string) string {
	for i := 0; i < len(q); i++ {
		if q[i] == '.' {
			end := len(q)
			for end > i+1 && q[end-1] == '0' {
				end--
			}
			if end == i+1 {
				end = i
			}
			return q[:end]
		}
	}
	return q
}

// modifierNames reads the option names of a line snapshot ([{name, ...}] as the cashier sends them).
func modifierNames(raw []byte) []string {
	names := []string{}
	var items []json.RawMessage
	if json.Unmarshal(raw, &items) != nil {
		return names
	}
	for _, it := range items {
		var obj struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(it, &obj) == nil && obj.Name != "" {
			names = append(names, obj.Name)
			continue
		}
		var s string
		if json.Unmarshal(it, &s) == nil && s != "" {
			names = append(names, s)
		}
	}
	return names
}

// Link is the handler to register for api.MutationReceiptLink.
func Link() syncapi.Handler { return syncapi.HandlerFunc(link) }

type linkIn struct {
	OrderID uuid.UUID `json:"order_id"`
	Token   string    `json:"token"`
}

func reject(code, title, format string, args ...any) *apperr.Error {
	return apperr.New(apperr.KindUnprocessable, code, title).WithDetail(format, args...)
}

func link(ctx context.Context, tx pgx.Tx, d syncapi.Device, m syncapi.Mutation) (syncapi.Verdict, error) {
	var in linkIn
	if err := json.Unmarshal(m.Payload, &in); err != nil || in.OrderID == uuid.Nil || !api.ParseToken(in.Token) {
		return syncapi.Verdict{}, reject(api.RejectInvalidPayload, "Isi tautan struk tidak valid", "order_id dan token (22 karakter base64url) wajib.")
	}
	q := store.New(tx)

	member, err := q.IsMember(ctx, store.IsMemberParams{BusinessID: d.BusinessID, ID: m.ActorID})
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if !member {
		return syncapi.Verdict{}, reject(api.RejectUnknownActor, "Pelaku bukan anggota usaha ini", "actor_id %s tidak dikenal di usaha ini.", m.ActorID)
	}

	order, err := q.OrderForLink(ctx, store.OrderForLinkParams{BusinessID: d.BusinessID, ID: in.OrderID})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && order.OutletID != d.OutletID) {
		return syncapi.Verdict{}, reject(api.RejectOrderNotFound, "Pesanan tidak ditemukan", "Pesanan %s tidak ada di outlet perangkat ini.", in.OrderID)
	}
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if !paidStatuses[order.Status] {
		return syncapi.Verdict{}, reject(api.RejectOrderNotPaid, "Pesanan belum lunas", "Tautan struk hanya untuk pesanan lunas (status %s).", order.Status)
	}

	hash := api.HashToken(in.Token)
	createdAt := m.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now()
	}
	n, err := q.InsertLink(ctx, store.InsertLinkParams{
		BusinessID: d.BusinessID, TokenHash: hash, OrderID: in.OrderID, DeviceID: d.ID,
		CreatedBy: m.ActorID, CreatedAt: createdAt,
	})
	if err != nil {
		return syncapi.Verdict{}, fmt.Errorf("insert receipt link: %w", err)
	}
	if n == 1 {
		return syncapi.Verdict{}, nil
	}
	// Nothing inserted: the same token is already stored. A resend for the same order is done; the
	// token of another order (of this business, or of another one: the hash is unique) is refused.
	prev, err := q.LinkOrderOf(ctx, store.LinkOrderOfParams{BusinessID: d.BusinessID, TokenHash: hash})
	if err == nil && prev == in.OrderID {
		return syncapi.Verdict{}, nil
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return syncapi.Verdict{}, err
	}
	return syncapi.Verdict{}, reject(api.RejectTokenTaken, "Token struk sudah dipakai", "Buat token baru untuk pesanan ini.")
}

// SequenceOf is the day's counter of a receipt number `{outlet}-{device}-{YYMMDD}-{urut}` without leading
// zeros ("KMG-K1-261206-0042" -> "42"). A number that does not end that way (a foreign or renumbered one)
// has none.
func SequenceOf(number string) string {
	i := strings.LastIndexByte(number, '-')
	if i < 0 || i == len(number)-1 {
		return ""
	}
	tail := number[i+1:]
	for _, c := range tail {
		if c < '0' || c > '9' {
			return ""
		}
	}
	tail = strings.TrimLeft(tail, "0")
	if tail == "" {
		return "0"
	}
	return tail
}

// percentText turns basis points into a percent without trailing zeros: 1100 -> "11", 550 -> "5.5".
func percentText(bp int64) string {
	whole, frac := bp/100, bp%100
	if frac == 0 {
		return strconv.FormatInt(whole, 10)
	}
	return strings.TrimRight(fmt.Sprintf("%d.%02d", whole, frac), "0")
}

// qtyMilli reads numeric(12,3) text ("2.500") as thousandths.
func qtyMilli(q string) int64 {
	whole, frac, _ := strings.Cut(q, ".")
	for len(frac) < 3 {
		frac += "0"
	}
	w, _ := strconv.ParseInt(whole, 10, 64)
	f, _ := strconv.ParseInt(frac[:3], 10, 64)
	if strings.HasPrefix(whole, "-") {
		f = -f
	}
	return w*1000 + f
}

func milliText(m int64) string { return trimQty(fmt.Sprintf("%d.%03d", m/1000, m%1000)) }

// chargeRows reads the per-tax and per-fee amounts the order was paid with (orders.charges). Taxes are listed whenever
// the order stored a list (the cashier's receipt does the same, so one named tax reads alike on both); an order with
// one plain tax stores none, so that receipt is exactly what it was.
func chargeRows(raw []byte) (taxes, fees []api.Charge) {
	var d struct {
		Taxes []struct {
			Name   string `json:"name"`
			RateBP int64  `json:"rate_bp"`
			Amount int64  `json:"amount"`
		} `json:"taxes"`
		Fees []struct {
			Name   string `json:"name"`
			Amount int64  `json:"amount"`
		} `json:"fees"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &d) != nil {
		return nil, nil
	}
	if len(d.Taxes) > 0 {
		for _, t := range d.Taxes {
			taxes = append(taxes, api.Charge{Name: t.Name, RateBP: t.RateBP, Amount: t.Amount})
		}
	}
	for _, f := range d.Fees {
		fees = append(fees, api.Charge{Name: f.Name, Amount: f.Amount})
	}
	return taxes, fees
}

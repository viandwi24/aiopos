package fnbqrorder

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	platform "pos/api/internal/core/platform/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/modules/fnbqrorder/api"
	"pos/api/internal/modules/fnbqrorder/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/tenant"
)

// OrderReader serves the sync entity fnb_qr_order: the requests of the device's outlet that wait for the
// cashier, with their lines and frozen prices. A request that was accepted or rejected is gone for the
// device (archive), so every tablet drops it as soon as one of them decided.
func OrderReader() syncapi.Reader { return orderReader{} }

type orderReader struct{}

type lineData struct {
	ID           uuid.UUID       `json:"id"`
	VariantID    uuid.UUID       `json:"variant_id"`
	ProductID    uuid.UUID       `json:"product_id"`
	ProductName  string          `json:"product_name"`
	VariantName  string          `json:"variant_name"`
	CategoryID   *uuid.UUID      `json:"category_id"`
	Qty          int             `json:"qty"`
	UnitPrice    int64           `json:"unit_price"`
	Modifiers    json.RawMessage `json:"modifiers"`
	ModifiersSum int64           `json:"modifiers_total"`
	TaxExempt    bool            `json:"tax_exempt"`
	FeeFlag      bool            `json:"fee_flag"`
	Note         string          `json:"note"`
}

type orderData struct {
	ID           uuid.UUID  `json:"id"`
	OutletID     uuid.UUID  `json:"outlet_id"`
	TableID      *uuid.UUID `json:"table_id"` // null for a kiosk order (PKG-02)
	TableName    string     `json:"table_name"`
	CustomerName string     `json:"customer_name"`
	Note         string     `json:"note"`
	Subtotal     int64      `json:"subtotal"`
	CreatedAt    time.Time  `json:"created_at"`
	Lines        []lineData `json:"lines"`
	// Pay is set for a pay-now request that is paid: the till makes the bill with BillID and pays it with the intent.
	Pay *payData `json:"pay,omitempty"`
}

type payData struct {
	BillID     uuid.UUID `json:"bill_id"`
	IntentID   uuid.UUID `json:"intent_id"`
	MethodCode string    `json:"method_code"`
	Total      int64     `json:"total"`
	// Pricing is the pricing block the total was quoted with; the till prices the bill with it (PAR-16).
	Pricing json.RawMessage `json:"pricing,omitempty"`
}

type head struct {
	id, outlet     uuid.UUID
	table          uuid.NullUUID
	tableName      string
	customer, note *string
	subtotal       int64
	created        time.Time
	pay            *payData
}

// payOf is the payment data of a paid pay-now request; nil for every other request.
func payOf(mode, status, method string, total int64, bill, intent uuid.NullUUID, pricing []byte) *payData {
	if mode != api.PayNow || status != api.PaymentPaid || !bill.Valid || !intent.Valid {
		return nil
	}
	return &payData{BillID: bill.UUID, IntentID: intent.UUID, MethodCode: method, Total: total, Pricing: pricing}
}

func encodeAll(ctx context.Context, q *store.Queries, businessID uuid.UUID, heads []head) ([]json.RawMessage, error) {
	ids := make([]uuid.UUID, 0, len(heads))
	for _, h := range heads {
		ids = append(ids, h.id)
	}
	rows, err := q.QrOrderLines(ctx, store.QrOrderLinesParams{BusinessID: businessID, Ids: ids})
	if err != nil {
		return nil, err
	}
	by := map[uuid.UUID][]lineData{}
	for _, r := range rows {
		l := lineData{
			ID: r.ID, VariantID: r.VariantID, ProductID: r.ProductID, ProductName: r.ProductName, VariantName: r.VariantName,
			Qty: int(r.Qty), UnitPrice: r.UnitPrice, Modifiers: r.Modifiers, ModifiersSum: r.ModifiersTotal, TaxExempt: r.TaxExempt, FeeFlag: r.FeeFlag,
		}
		if r.CategoryID.Valid {
			id := r.CategoryID.UUID
			l.CategoryID = &id
		}
		if r.Note.Valid {
			l.Note = r.Note.String
		}
		by[r.QrOrderID] = append(by[r.QrOrderID], l)
	}
	out := make([]json.RawMessage, 0, len(heads))
	for _, h := range heads {
		d := orderData{ID: h.id, OutletID: h.outlet, TableName: h.tableName, Subtotal: h.subtotal, CreatedAt: h.created, Lines: by[h.id], Pay: h.pay}
		if h.table.Valid {
			id := h.table.UUID
			d.TableID = &id
		}
		if d.Lines == nil {
			d.Lines = []lineData{}
		}
		if h.customer != nil {
			d.CustomerName = *h.customer
		}
		if h.note != nil {
			d.Note = *h.note
		}
		raw, err := json.Marshal(d)
		if err != nil {
			return nil, err
		}
		out = append(out, raw)
	}
	return out, nil
}

func (orderReader) Read(ctx context.Context, tx pgx.Tx, d syncapi.Device, ids []uuid.UUID) (map[uuid.UUID]json.RawMessage, error) {
	q := store.New(tx)
	rows, err := q.ReadQrOrders(ctx, store.ReadQrOrdersParams{BusinessID: d.BusinessID, OutletID: d.OutletID, Ids: ids})
	if err != nil {
		return nil, err
	}
	heads := make([]head, 0, len(rows))
	for _, r := range rows {
		if r.Status != api.StatusPending {
			continue // decided: gone for the device
		}
		if r.PayMode == api.PayNow && r.PaymentStatus != api.PaymentPaid {
			continue // not paid yet: the till does not see it
		}
		heads = append(heads, head{r.ID, r.OutletID, r.TableID, r.TableName, textPtr(r.CustomerName), textPtr(r.Note), r.Subtotal, r.CreatedAt,
			payOf(r.PayMode, r.PaymentStatus, r.PayMethodCode, r.Total.Int64, r.BillID, r.IntentID, r.PayPricing)})
	}
	raws, err := encodeAll(ctx, q, d.BusinessID, heads)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]json.RawMessage, len(heads))
	for i, h := range heads {
		out[h.id] = raws[i]
	}
	return out, nil
}

func (orderReader) Snapshot(ctx context.Context, tx pgx.Tx, d syncapi.Device, after uuid.UUID, limit int) ([]syncapi.Item, error) {
	q := store.New(tx)
	rows, err := q.SnapshotQrOrders(ctx, store.SnapshotQrOrdersParams{BusinessID: d.BusinessID, OutletID: d.OutletID, After: after, MaxRows: int32(limit)})
	if err != nil {
		return nil, err
	}
	heads := make([]head, 0, len(rows))
	for _, r := range rows {
		heads = append(heads, head{r.ID, r.OutletID, r.TableID, r.TableName, textPtr(r.CustomerName), textPtr(r.Note), r.Subtotal, r.CreatedAt,
			payOf(r.PayMode, r.PaymentStatus, r.PayMethodCode, r.Total.Int64, r.BillID, r.IntentID, r.PayPricing)})
	}
	raws, err := encodeAll(ctx, q, d.BusinessID, heads)
	if err != nil {
		return nil, err
	}
	out := make([]syncapi.Item, 0, len(heads))
	for i, h := range heads {
		out = append(out, syncapi.Item{ID: h.id, Data: raws[i]})
	}
	return out, nil
}

// ResolveHandler is the handler to register for api.MutationResolve (cmd/api/modules_qrorder.go).
// modules says whether the module is on for the business of the device.
func ResolveHandler(modules platform.Modules) syncapi.Handler {
	return syncapi.HandlerFunc(func(ctx context.Context, tx pgx.Tx, d syncapi.Device, m syncapi.Mutation) (syncapi.Verdict, error) {
		return resolve(ctx, tx, modules, d, m)
	})
}

// resolveIn is the fnb.qr_order.resolve payload. Accepting names the bill the device saved from the
// request (it sent order.save_open first, so the bill is on the server before this runs).
type resolveIn struct {
	QrOrderID uuid.UUID  `json:"qr_order_id"`
	Decision  string     `json:"decision"`
	OrderID   *uuid.UUID `json:"order_id"`
	Reason    string     `json:"reason"`
}

func reject(code, title, format string, args ...any) error {
	return apperr.New(apperr.KindUnprocessable, code, title).WithDetail(format, args...)
}

func resolve(ctx context.Context, tx pgx.Tx, modules platform.Modules, d syncapi.Device, m syncapi.Mutation) (syncapi.Verdict, error) {
	var in resolveIn
	if err := json.Unmarshal(m.Payload, &in); err != nil || in.QrOrderID == uuid.Nil {
		return syncapi.Verdict{}, reject(api.RejectInvalidPayload, "Isi tidak valid", "Payload bukan JSON fnb.qr_order.resolve yang benar (qr_order_id wajib).")
	}
	in.Reason = strings.TrimSpace(in.Reason)
	switch in.Decision {
	case api.DecisionAccept:
		if in.OrderID == nil || *in.OrderID == uuid.Nil {
			return syncapi.Verdict{}, reject(api.RejectInvalidPayload, "Isi tidak valid", "Menerima pesanan wajib menyebut order_id tagihannya.")
		}
	case api.DecisionReject:
		if len([]rune(in.Reason)) > api.MaxRejectReason {
			return syncapi.Verdict{}, reject(api.RejectInvalidPayload, "Isi tidak valid", "Alasan paling panjang %d karakter.", api.MaxRejectReason)
		}
	default:
		return syncapi.Verdict{}, reject(api.RejectInvalidPayload, "Isi tidak valid", "decision harus accept atau reject.")
	}

	keys, err := modules.ActiveKeys(tenant.WithBusiness(ctx, d.BusinessID), tx)
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if !keys[api.Key] {
		return syncapi.Verdict{}, reject(api.RejectModuleOff, "Modul belum aktif", "Modul Pesan lewat QR tidak menyala di usaha ini.")
	}
	q := store.New(tx)
	actor, err := q.GetMember(ctx, store.GetMemberParams{BusinessID: d.BusinessID, ID: m.ActorID, OutletID: d.OutletID})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (actor.Status != "active" || !actor.OutletOk.Bool)) {
		return syncapi.Verdict{}, reject(api.RejectUnknownActor, "Kasir bukan anggota usaha ini", "actor_id %s tidak dikenal di outlet ini.", m.ActorID)
	}
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if !auth.Effective(auth.Role(actor.Role), actor.PermissionsAdd, actor.PermissionsRemove).Has(auth.Permission(api.PermConfirm)) {
		return syncapi.Verdict{}, reject(api.RejectNotAllowed, "Tidak punya izin", "Pelaku tidak boleh memutuskan pesanan QR (izin %s).", api.PermConfirm)
	}

	o, err := q.LockQrOrder(ctx, store.LockQrOrderParams{BusinessID: d.BusinessID, ID: in.QrOrderID})
	if errors.Is(err, pgx.ErrNoRows) {
		return syncapi.Verdict{}, reject(api.RejectUnknownRequest, "Pesanan QR tidak dikenal", "Pesanan QR %s tidak ada di usaha ini.", in.QrOrderID)
	}
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if o.OutletID != d.OutletID {
		return syncapi.Verdict{}, reject(api.RejectWrongScope, "Pesanan outlet lain", "Pesanan QR %s milik outlet lain.", in.QrOrderID)
	}
	if o.Status != api.StatusPending {
		// Decided already (this same mutation again, or another tablet was first). The first decision
		// stands; two bills made from one request are for the owner to see.
		if in.Decision == api.DecisionAccept && o.Status == api.StatusAccepted && o.OrderID.Valid && o.OrderID.UUID != *in.OrderID {
			return syncapi.Verdict{NeedsReview: true, Code: api.ReviewDoubleAccept}, nil
		}
		return syncapi.Verdict{}, nil
	}

	if in.Decision == api.DecisionReject && o.PayMode == api.PayNow && (o.PaymentStatus == api.PaymentPaid || o.PaymentStatus == api.PaymentAwaiting) {
		return syncapi.Verdict{}, reject(api.RejectAlreadyPaid, "Sudah dibayar", "Pesanan QR %s sudah dibayar atau sedang dibayar lewat QRIS; terima pesanannya (uang tidak bisa dikembalikan dari sini).", in.QrOrderID)
	}
	status, reason := api.StatusRejected, text(in.Reason)
	var orderID uuid.NullUUID
	if in.Decision == api.DecisionAccept {
		// A paid request becomes exactly the bill the server named when the guest was quoted: the intent was made for
		// that order id (core/sales/qris.go claims it only for that order).
		if o.PayMode == api.PayNow {
			if o.PaymentStatus != api.PaymentPaid {
				return syncapi.Verdict{}, reject(api.RejectNotPaid, "Belum dibayar", "Pesanan QR %s belum dibayar; tunggu lunas.", in.QrOrderID)
			}
			if !o.BillID.Valid || o.BillID.UUID != *in.OrderID {
				return syncapi.Verdict{}, reject(api.RejectBillMismatch, "Tagihan tidak cocok", "Pesanan QR %s harus menjadi tagihan %s.", in.QrOrderID, o.BillID.UUID)
			}
		}
		bill, err := q.LockOrder(ctx, store.LockOrderParams{BusinessID: d.BusinessID, ID: *in.OrderID})
		if errors.Is(err, pgx.ErrNoRows) {
			return syncapi.Verdict{}, reject(api.RejectUnknownOrder, "Tagihan belum ada", "Tagihan %s belum ada di server; kirim order.save_open lebih dulu.", *in.OrderID)
		}
		if err != nil {
			return syncapi.Verdict{}, err
		}
		if bill.OutletID != d.OutletID {
			return syncapi.Verdict{}, reject(api.RejectWrongScope, "Tagihan outlet lain", "Tagihan %s milik outlet lain.", *in.OrderID)
		}
		status, reason, orderID = api.StatusAccepted, text(""), nullUUID(*in.OrderID)
	}
	if _, err := q.ResolveQrOrder(ctx, store.ResolveQrOrderParams{
		BusinessID: d.BusinessID, ID: in.QrOrderID, Status: status, OrderID: orderID,
		DecidedBy: nullUUID(m.ActorID), RejectReason: reason,
	}); err != nil {
		return syncapi.Verdict{}, err
	}
	// Late in the transaction: the change_log lock is held until commit. The row is not pending any
	// more, so the pull answers archive and every tablet drops it.
	return syncapi.Verdict{}, q.InsertChangeLog(ctx, store.InsertChangeLogParams{
		BusinessID: d.BusinessID, OutletID: nullUUID(o.OutletID), Entity: api.EntityOrder, EntityID: in.QrOrderID, Op: "archive",
	})
}

package storefront

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	platform "pos/api/internal/core/platform/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/modules/storefront/api"
	"pos/api/internal/modules/storefront/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/tenant"
)

// OrderReader serves the sync entity storefront_order: the confirmed online orders of the device's outlet that no bill was
// made from yet, with their frozen lines. No buyer data ever goes to a device (the name, phone and address stay in the
// admin). An order that was linked, shipped or cancelled is gone for the device (archive).
func OrderReader() syncapi.Reader { return orderReader{} }

type orderReader struct{}

type lineData struct {
	ID          uuid.UUID  `json:"id"`
	VariantID   uuid.UUID  `json:"variant_id"`
	ProductID   uuid.UUID  `json:"product_id"`
	ProductName string     `json:"product_name"`
	VariantName string     `json:"variant_name"`
	CategoryID  *uuid.UUID `json:"category_id"`
	Qty         int        `json:"qty"`
	UnitPrice   int64      `json:"unit_price"`
	TaxExempt   bool       `json:"tax_exempt"`
	FeeFlag     bool       `json:"fee_flag"`
}

type orderData struct {
	ID            uuid.UUID  `json:"id"`
	OutletID      uuid.UUID  `json:"outlet_id"`
	Code          string     `json:"code"`
	Fulfillment   string     `json:"fulfillment"`
	PayMethod     string     `json:"pay_method"`
	PaymentStatus string     `json:"payment_status"`
	GoodsTotal    int64      `json:"goods_total"`
	ShippingFee   int64      `json:"shipping_fee"`
	Total         int64      `json:"total"`
	BillID        uuid.UUID  `json:"bill_id"`
	IntentID      *uuid.UUID `json:"intent_id"`
	IntentMethod  string     `json:"intent_method"`
	CreatedAt     time.Time  `json:"created_at"`
	Lines         []lineData `json:"lines"`
	// Pricing is the copy of the rates the total was quoted with (the cashier's Pricing block); absent on orders from before it
	// was kept. The till prices the bill with it plus the shipping fee as a fee after rounding.
	Pricing json.RawMessage `json:"pricing,omitempty"`
}

type head struct {
	id, outlet, bill uuid.UUID
	code, fulfill    string
	method, pstatus  string
	goods            int64
	shipping, total  int64
	intent           uuid.NullUUID
	intentMethod     string
	created          time.Time
	pricing          []byte
}

func encodeAll(ctx context.Context, q *store.Queries, businessID uuid.UUID, heads []head) ([]json.RawMessage, error) {
	ids := make([]uuid.UUID, 0, len(heads))
	for _, h := range heads {
		ids = append(ids, h.id)
	}
	rows, err := q.OrderLines(ctx, store.OrderLinesParams{BusinessID: businessID, Ids: ids})
	if err != nil {
		return nil, err
	}
	by := map[uuid.UUID][]lineData{}
	for _, r := range rows {
		l := lineData{ID: r.ID, VariantID: r.VariantID, ProductID: r.ProductID, ProductName: r.ProductName, VariantName: r.VariantName,
			Qty: int(r.Qty), UnitPrice: r.UnitPrice, TaxExempt: r.TaxExempt, FeeFlag: r.FeeFlag}
		if r.CategoryID.Valid {
			id := r.CategoryID.UUID
			l.CategoryID = &id
		}
		by[r.OrderID] = append(by[r.OrderID], l)
	}
	out := make([]json.RawMessage, 0, len(heads))
	for _, h := range heads {
		d := orderData{ID: h.id, OutletID: h.outlet, Code: h.code, Fulfillment: h.fulfill, PayMethod: h.method, PaymentStatus: h.pstatus,
			GoodsTotal: h.goods, ShippingFee: h.shipping, Total: h.total, BillID: h.bill, IntentMethod: h.intentMethod, CreatedAt: h.created, Lines: by[h.id]}
		if len(h.pricing) > 0 {
			d.Pricing = h.pricing
		}
		if h.intent.Valid {
			id := h.intent.UUID
			d.IntentID = &id
		}
		if d.Lines == nil {
			d.Lines = []lineData{}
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
	rows, err := q.ReadSyncOrders(ctx, store.ReadSyncOrdersParams{BusinessID: d.BusinessID, OutletID: d.OutletID, Ids: ids})
	if err != nil {
		return nil, err
	}
	heads := make([]head, 0, len(rows))
	for _, r := range rows {
		if !visibleToTill(r.Status, r.OrderID.Valid) {
			continue // not confirmed, or already a bill: gone for the device
		}
		heads = append(heads, head{r.ID, r.OutletID, r.BillID, r.Code, r.Fulfillment, r.PayMethod, r.PaymentStatus, r.GoodsTotal, r.ShippingFee, r.Total, r.IntentID, r.IntentMethod, r.CreatedAt, r.Pricing})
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
	rows, err := q.SnapshotSyncOrders(ctx, store.SnapshotSyncOrdersParams{BusinessID: d.BusinessID, OutletID: d.OutletID, After: after, MaxRows: int32(limit)})
	if err != nil {
		return nil, err
	}
	heads := make([]head, 0, len(rows))
	for _, r := range rows {
		heads = append(heads, head{r.ID, r.OutletID, r.BillID, r.Code, r.Fulfillment, r.PayMethod, r.PaymentStatus, r.GoodsTotal, r.ShippingFee, r.Total, r.IntentID, r.IntentMethod, r.CreatedAt, r.Pricing})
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

// LinkHandler is the handler to register for api.MutationLink (cmd/api/modules_storefront.go). modules says whether the module
// is on for the business of the device.
func LinkHandler(modules platform.Modules) syncapi.Handler {
	return syncapi.HandlerFunc(func(ctx context.Context, tx pgx.Tx, d syncapi.Device, m syncapi.Mutation) (syncapi.Verdict, error) {
		return link(ctx, tx, modules, d, m)
	})
}

// linkIn is the storefront.order.link payload: the order and the open bill the device saved from it (order.save_open is sent
// first, so the bill is on the server before this runs).
type linkIn struct {
	StorefrontOrderID uuid.UUID `json:"storefront_order_id"`
	OrderID           uuid.UUID `json:"order_id"`
}

func reject(code, title, format string, args ...any) error {
	return apperr.New(apperr.KindUnprocessable, code, title).WithDetail(format, args...)
}

func link(ctx context.Context, tx pgx.Tx, modules platform.Modules, d syncapi.Device, m syncapi.Mutation) (syncapi.Verdict, error) {
	var in linkIn
	if err := json.Unmarshal(m.Payload, &in); err != nil || in.StorefrontOrderID == uuid.Nil || in.OrderID == uuid.Nil {
		return syncapi.Verdict{}, reject(api.RejectInvalidPayload, "Isi tidak valid", "Payload bukan JSON storefront.order.link yang benar (storefront_order_id dan order_id wajib).")
	}
	keys, err := modules.ActiveKeys(tenant.WithBusiness(ctx, d.BusinessID), tx)
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if !keys[api.Key] {
		return syncapi.Verdict{}, reject(api.RejectModuleOff, "Modul belum aktif", "Modul Toko online tidak menyala di usaha ini.")
	}
	q := store.New(tx)
	actor, err := q.GetMember(ctx, store.GetMemberParams{BusinessID: d.BusinessID, ID: m.ActorID, OutletID: d.OutletID})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (actor.Status != "active" || !actor.OutletOk.Bool)) {
		return syncapi.Verdict{}, reject(api.RejectUnknownActor, "Kasir bukan anggota usaha ini", "actor_id %s tidak dikenal di outlet ini.", m.ActorID)
	}
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if !auth.Effective(auth.Role(actor.Role), actor.PermissionsAdd, actor.PermissionsRemove).Has(auth.Permission(api.PermLink)) {
		return syncapi.Verdict{}, reject(api.RejectNotAllowed, "Tidak punya izin", "Pelaku tidak boleh membuat tagihan dari pesanan online (izin %s).", api.PermLink)
	}
	o, err := q.LockOrder(ctx, store.LockOrderParams{BusinessID: d.BusinessID, ID: in.StorefrontOrderID})
	if errors.Is(err, pgx.ErrNoRows) {
		return syncapi.Verdict{}, reject(api.RejectUnknownOrder, "Pesanan online tidak dikenal", "Pesanan online %s tidak ada di usaha ini.", in.StorefrontOrderID)
	}
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if o.OutletID != d.OutletID {
		return syncapi.Verdict{}, reject(api.RejectWrongScope, "Pesanan outlet lain", "Pesanan online %s milik outlet lain.", in.StorefrontOrderID)
	}
	if o.OrderID.Valid {
		return syncapi.Verdict{}, nil // linked already (this same mutation again): the first stands
	}
	if o.Status != api.StatusConfirmed && o.Status != api.StatusProcessing {
		return syncapi.Verdict{}, reject(api.RejectNotConfirmed, "Pesanan belum dikonfirmasi", "Pesanan online %s berstatus %s.", in.StorefrontOrderID, o.Status)
	}
	// The bill must be exactly the one the server named when the order was made (a QRIS charge was made for that id).
	if in.OrderID != o.BillID {
		return syncapi.Verdict{}, reject(api.RejectBillMismatch, "Tagihan tidak cocok", "Pesanan online %s harus menjadi tagihan %s.", in.StorefrontOrderID, o.BillID)
	}
	bill, err := q.LockBill(ctx, store.LockBillParams{BusinessID: d.BusinessID, ID: in.OrderID})
	if errors.Is(err, pgx.ErrNoRows) {
		return syncapi.Verdict{}, reject(api.RejectUnknownBill, "Tagihan belum ada", "Tagihan %s belum ada di server; kirim order.save_open lebih dulu.", in.OrderID)
	}
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if bill.OutletID != d.OutletID {
		return syncapi.Verdict{}, reject(api.RejectWrongScope, "Tagihan outlet lain", "Tagihan %s milik outlet lain.", in.OrderID)
	}
	if _, err := q.LinkOrderToBill(ctx, store.LinkOrderToBillParams{BusinessID: d.BusinessID, ID: in.StorefrontOrderID, OrderID: nullUUID(in.OrderID)}); err != nil {
		return syncapi.Verdict{}, err
	}
	if err := addEvent(ctx, q, d.BusinessID, in.StorefrontOrderID, "note", "", "", "Tagihan dibuat di kasir", m.ActorID); err != nil {
		return syncapi.Verdict{}, err
	}
	// Late in the transaction: the change_log lock is held until commit. The order is a bill now, so every tablet drops it.
	return syncapi.Verdict{}, logOrder(ctx, q, d.BusinessID, o.OutletID, in.StorefrontOrderID, false)
}

package http

import (
	"net/http"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"pos/api/internal/http/gen"
	purchasing "pos/api/internal/modules/purchasing/api"
	"pos/api/internal/platform/httpx"
)

func toGenOrder(o purchasing.Order, detail bool) gen.PurchasingOrder {
	out := gen.PurchasingOrder{
		Id: o.ID, Number: o.Number, Status: gen.PurchasingOrderStatus(o.Status), SupplierId: o.SupplierID,
		SupplierName: o.SupplierName, OutletId: o.OutletID, OutletName: o.OutletName, ExpectedDate: optDate(o.ExpectedDate),
		Note: optText(o.Note), Total: o.Total, LineCount: o.LineCount, CreatedAt: o.CreatedAt, OrderedAt: o.OrderedAt,
		ClosedAt: o.ClosedAt, CancelledAt: o.CancelledAt,
	}
	if !detail {
		return out
	}
	lines := make([]gen.PurchasingOrderLine, 0, len(o.Lines))
	for _, l := range o.Lines {
		lines = append(lines, gen.PurchasingOrderLine{
			Id: l.ID, Kind: gen.PurchasingOrderLineKind(l.Kind), ItemId: l.ItemID, Name: l.Name, Unit: l.Unit, Qty: l.Qty,
			Received: l.Received, UnitCost: l.UnitCost, LineTotal: l.LineTotal,
		})
	}
	receipts := make([]gen.PurchasingReceipt, 0, len(o.Receipts))
	for _, rc := range o.Receipts {
		rl := make([]gen.PurchasingReceiptLine, 0, len(rc.Lines))
		for _, l := range rc.Lines {
			rl = append(rl, gen.PurchasingReceiptLine{
				Id: l.ID, OrderLineId: l.OrderLineID, Kind: gen.PurchasingReceiptLineKind(l.Kind), ItemId: l.ItemID,
				Name: l.Name, Qty: l.Qty, UnitCost: l.UnitCost, LineTotal: l.LineTotal,
			})
		}
		g := gen.PurchasingReceipt{
			Id: rc.ID, Number: rc.Number, OrderId: rc.OrderID, Total: rc.Total, CostUpdated: rc.CostUpdated, Note: optText(rc.Note),
			ReceivedAt: rc.ReceivedAt, DueDate: optDate(rc.DueDate), Lines: rl,
		}
		if rc.BillID.Valid {
			id := openapi_types.UUID(rc.BillID.UUID)
			g.BillId = &id
		}
		receipts = append(receipts, g)
	}
	out.Lines, out.Receipts = &lines, &receipts
	return out
}

func orderInput(id openapi_types.UUID, supplier, outlet openapi_types.UUID, expected *openapi_types.Date, note *string, lines *[]gen.PurchasingLineInput) purchasing.OrderInput {
	in := purchasing.OrderInput{
		ID: id, SupplierID: supplier, OutletID: outlet, ExpectedDate: purchasingDate(expected), Note: stockStr(note),
	}
	if lines != nil {
		for _, l := range *lines {
			li := purchasing.LineInput{Kind: string(l.Kind), ItemID: l.ItemId, Qty: l.Qty}
			if l.Id != nil {
				li.ID = uuid.UUID(*l.Id)
			}
			if l.UnitCost != nil {
				li.UnitCost = *l.UnitCost
			}
			in.Lines = append(in.Lines, li)
		}
	}
	return in
}

func (a apiWithPurchasing) GetPurchasingOrders(w http.ResponseWriter, r *http.Request, q gen.GetPurchasingOrdersParams) {
	p, outlets, ok := purchasingCaller(w, r)
	if !ok {
		return
	}
	f := purchasing.OrderFilter{Outlets: outlets, SupplierID: stockUUID(q.SupplierId), Limit: stockInt(q.Limit), Offset: stockInt(q.Offset)}
	if q.Status != nil {
		f.Status = string(*q.Status)
	}
	items, err := a.svc.Orders(r.Context(), p.BusinessID, f)
	out := make([]gen.PurchasingOrder, 0, len(items))
	for _, o := range items {
		out = append(out, toGenOrder(o, false))
	}
	purchasingWrite(w, r, http.StatusOK, map[string]any{"items": out}, err)
}

func (a apiWithPurchasing) PostPurchasingOrders(w http.ResponseWriter, r *http.Request, _ gen.PostPurchasingOrdersParams) {
	p, outlets, ok := purchasingCaller(w, r)
	if !ok {
		return
	}
	var in gen.PostPurchasingOrdersJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	o, err := a.svc.CreateOrder(r.Context(), p.BusinessID, orderInput(in.Id, in.SupplierId, in.OutletId, in.ExpectedDate, in.Note, in.Lines), outlets, purchasingActor(p))
	purchasingWrite(w, r, http.StatusCreated, toGenOrder(o, true), err)
}

func (a apiWithPurchasing) GetPurchasingOrdersOrderId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.GetPurchasingOrdersOrderIdParams) {
	p, outlets, ok := purchasingCaller(w, r)
	if !ok {
		return
	}
	o, err := a.svc.Order(r.Context(), p.BusinessID, id, outlets)
	purchasingWrite(w, r, http.StatusOK, toGenOrder(o, true), err)
}

func (a apiWithPurchasing) PutPurchasingOrdersOrderId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PutPurchasingOrdersOrderIdParams) {
	p, outlets, ok := purchasingCaller(w, r)
	if !ok {
		return
	}
	var in gen.PutPurchasingOrdersOrderIdJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	o, err := a.svc.SetOrder(r.Context(), p.BusinessID, id, orderInput(id, in.SupplierId, in.OutletId, in.ExpectedDate, in.Note, in.Lines), outlets)
	purchasingWrite(w, r, http.StatusOK, toGenOrder(o, true), err)
}

func (a apiWithPurchasing) PostPurchasingOrdersOrderIdPlace(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostPurchasingOrdersOrderIdPlaceParams) {
	p, outlets, ok := purchasingCaller(w, r)
	if !ok {
		return
	}
	o, err := a.svc.PlaceOrder(r.Context(), p.BusinessID, id, outlets)
	purchasingWrite(w, r, http.StatusOK, toGenOrder(o, true), err)
}

func (a apiWithPurchasing) PostPurchasingOrdersOrderIdCancel(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostPurchasingOrdersOrderIdCancelParams) {
	p, outlets, ok := purchasingCaller(w, r)
	if !ok {
		return
	}
	o, err := a.svc.CancelOrder(r.Context(), p.BusinessID, id, outlets)
	purchasingWrite(w, r, http.StatusOK, toGenOrder(o, true), err)
}

func (a apiWithPurchasing) PostPurchasingOrdersOrderIdClose(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostPurchasingOrdersOrderIdCloseParams) {
	p, outlets, ok := purchasingCaller(w, r)
	if !ok {
		return
	}
	o, err := a.svc.CloseOrder(r.Context(), p.BusinessID, id, outlets)
	purchasingWrite(w, r, http.StatusOK, toGenOrder(o, true), err)
}

func (a apiWithPurchasing) PostPurchasingOrdersOrderIdReceive(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostPurchasingOrdersOrderIdReceiveParams) {
	p, outlets, ok := purchasingCaller(w, r)
	if !ok {
		return
	}
	var in gen.PostPurchasingOrdersOrderIdReceiveJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	ri := purchasing.ReceiveInput{ReceiptID: in.ReceiptId, DueDate: purchasingDate(in.DueDate), Note: stockStr(in.Note)}
	ri.UpdateCost = in.UpdateCost != nil && *in.UpdateCost
	for _, l := range in.Lines {
		ri.Lines = append(ri.Lines, purchasing.ReceiveLine{OrderLineID: l.OrderLineId, Qty: l.Qty, UnitCost: l.UnitCost})
	}
	o, err := a.svc.Receive(r.Context(), p.BusinessID, id, ri, outlets, purchasingActor(p))
	purchasingWrite(w, r, http.StatusOK, toGenOrder(o, true), err)
}

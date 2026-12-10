package http

import (
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	stock "pos/api/internal/core/stock/api"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/httpx"
)

// Stock transfers between outlets (PKG-01). Who may call is the route policy's (stock.transfer, or
// report.view for the reads); outlet scope is applied by the service from the caller's scope.

func toGenTransfer(t stock.Transfer) gen.StockTransfer {
	lines := make([]gen.StockTransferLine, 0, len(t.Lines))
	for _, l := range t.Lines {
		lines = append(lines, gen.StockTransferLine{
			VariantId: l.VariantID, ProductName: l.ProductName, VariantName: l.VariantName, Sku: l.SKU, Qty: l.Qty,
			ReceivedQty: l.ReceivedQty, ShortQty: l.ShortQty,
		})
	}
	receipts := make([]gen.StockTransferReceipt, 0, len(t.Receipts))
	for _, r := range t.Receipts {
		receipts = append(receipts, gen.StockTransferReceipt{Id: r.ID, ReceivedAt: r.ReceivedAt, ReceivedByName: r.ReceivedByName, ClosedShort: r.ClosedShort, Note: r.Note})
	}
	return gen.StockTransfer{
		Id: t.ID, Number: t.Number, FromOutletId: t.FromOutletID, FromOutletName: t.FromOutletName, ToOutletId: t.ToOutletID,
		ToOutletName: t.ToOutletName, Status: gen.StockTransferStatus(t.Status), Note: t.Note, CreatedBy: t.CreatedBy,
		CreatedByName: t.CreatedByName, CreatedAt: t.CreatedAt, SentAt: t.SentAt, ClosedAt: t.ClosedAt, LineCount: t.LineCount,
		Lines: lines, Receipts: receipts,
	}
}

func transferLines(in []gen.StockTransferLineInput) []stock.TransferLineInput {
	out := make([]stock.TransferLineInput, 0, len(in))
	for _, l := range in {
		out = append(out, stock.TransferLineInput{VariantID: l.VariantId, Qty: l.Qty})
	}
	return out
}

func (a apiWithStock) GetStockTransfers(w http.ResponseWriter, r *http.Request, p gen.GetStockTransfersParams) {
	pr, outlets, ok := stockCaller(w, r, nil)
	if !ok {
		return
	}
	status := ""
	if p.Status != nil {
		status = string(*p.Status)
	}
	list, next, err := a.svc.Transfers(r.Context(), pr.BusinessID, outlets, status, stockStr(p.Cursor), stockInt(p.Limit))
	items := make([]gen.StockTransfer, 0, len(list))
	for _, t := range list {
		items = append(items, toGenTransfer(t))
	}
	writeStock(w, r, http.StatusOK, map[string]any{"items": items, "next_cursor": stockNext(next)}, err)
}

func (a apiWithStock) PostStockTransfers(w http.ResponseWriter, r *http.Request, _ gen.PostStockTransfersParams) {
	var in gen.PostStockTransfersJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	pr, outlets, ok := stockCaller(w, r, nil)
	if !ok {
		return
	}
	t, err := a.svc.CreateTransfer(r.Context(), pr.BusinessID, stock.TransferInput{
		ID: in.Id, FromOutletID: in.FromOutletId, ToOutletID: in.ToOutletId, Note: stockStr(in.Note), Lines: transferLines(in.Lines),
	}, outlets, stockActor(pr))
	writeStock(w, r, http.StatusCreated, toGenTransfer(t), err)
}

func (a apiWithStock) GetStockTransfersTransferId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.GetStockTransfersTransferIdParams) {
	pr, outlets, ok := stockCaller(w, r, nil)
	if !ok {
		return
	}
	t, err := a.svc.Transfer(r.Context(), pr.BusinessID, id, outlets)
	writeStock(w, r, http.StatusOK, toGenTransfer(t), err)
}

func (a apiWithStock) PutStockTransfersTransferIdLines(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PutStockTransfersTransferIdLinesParams) {
	var in gen.PutStockTransfersTransferIdLinesJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	pr, outlets, ok := stockCaller(w, r, nil)
	if !ok {
		return
	}
	t, err := a.svc.SetTransferLines(r.Context(), pr.BusinessID, id, in.Note, transferLines(in.Lines), outlets, stockActor(pr))
	writeStock(w, r, http.StatusOK, toGenTransfer(t), err)
}

func (a apiWithStock) PostStockTransfersTransferIdSend(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostStockTransfersTransferIdSendParams) {
	pr, outlets, ok := stockCaller(w, r, nil)
	if !ok {
		return
	}
	t, err := a.svc.SendTransfer(r.Context(), pr.BusinessID, id, outlets, stockActor(pr))
	writeStock(w, r, http.StatusOK, toGenTransfer(t), err)
}

func (a apiWithStock) PostStockTransfersTransferIdReceive(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostStockTransfersTransferIdReceiveParams) {
	var in gen.PostStockTransfersTransferIdReceiveJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	pr, outlets, ok := stockCaller(w, r, nil)
	if !ok {
		return
	}
	t, err := a.svc.ReceiveTransfer(r.Context(), pr.BusinessID, id, stock.ReceiveInput{
		ReceiptID: in.ReceiptId, Lines: transferLines(in.Lines), CloseShort: in.CloseShort != nil && *in.CloseShort, Note: stockStr(in.Note),
	}, outlets, stockActor(pr))
	writeStock(w, r, http.StatusOK, toGenTransfer(t), err)
}

func (a apiWithStock) PostStockTransfersTransferIdCancel(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostStockTransfersTransferIdCancelParams) {
	pr, outlets, ok := stockCaller(w, r, nil)
	if !ok {
		return
	}
	t, err := a.svc.CancelTransfer(r.Context(), pr.BusinessID, id, outlets, stockActor(pr))
	writeStock(w, r, http.StatusOK, toGenTransfer(t), err)
}

// PostStockTransfersTransferIdSendReceive sends a draft and receives it in full in one step (PAR-23).
func (a apiWithStock) PostStockTransfersTransferIdSendReceive(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostStockTransfersTransferIdSendReceiveParams) {
	pr, outlets, ok := stockCaller(w, r, nil)
	if !ok {
		return
	}
	t, err := a.svc.SendReceiveTransfer(r.Context(), pr.BusinessID, id, outlets, stockActor(pr))
	writeStock(w, r, http.StatusOK, toGenTransfer(t), err)
}

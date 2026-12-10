package http

import (
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"pos/api/internal/http/gen"
	purchasing "pos/api/internal/modules/purchasing/api"
	"pos/api/internal/platform/httpx"
)

func toGenBill(b purchasing.Bill, detail bool) gen.PurchasingBill {
	out := gen.PurchasingBill{
		Id: b.ID, Number: b.Number, SupplierId: b.SupplierID, SupplierName: b.SupplierName, OrderId: b.OrderID,
		ReceiptId: b.ReceiptID, OutletId: b.OutletID, Amount: b.Amount, Paid: b.Paid, Balance: b.Balance,
		DueDate: openapi_types.Date{Time: b.DueDate}, DaysOverdue: b.DaysOverdue, Status: gen.PurchasingBillStatus(b.Status),
		CreatedAt: b.CreatedAt,
	}
	if detail {
		pays := make([]gen.PurchasingPayment, 0, len(b.Payments))
		for _, p := range b.Payments {
			pays = append(pays, gen.PurchasingPayment{
				Id: p.ID, BillId: p.BillID, Amount: p.Amount, Method: gen.PurchasingPaymentMethod(p.Method),
				Note: optText(p.Note), PaidAt: p.PaidAt,
			})
		}
		out.Payments = &pays
	}
	return out
}

func (a apiWithPurchasing) GetPurchasingBills(w http.ResponseWriter, r *http.Request, q gen.GetPurchasingBillsParams) {
	p, outlets, ok := purchasingCaller(w, r)
	if !ok {
		return
	}
	f := purchasing.BillFilter{Outlets: outlets, SupplierID: stockUUID(q.SupplierId), Limit: stockInt(q.Limit), Offset: stockInt(q.Offset)}
	if q.Status != nil {
		f.Status = string(*q.Status)
	}
	items, err := a.svc.Bills(r.Context(), p.BusinessID, f)
	out := make([]gen.PurchasingBill, 0, len(items))
	for _, b := range items {
		out = append(out, toGenBill(b, false))
	}
	purchasingWrite(w, r, http.StatusOK, map[string]any{"items": out}, err)
}

func (a apiWithPurchasing) GetPurchasingBillsBillId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.GetPurchasingBillsBillIdParams) {
	p, outlets, ok := purchasingCaller(w, r)
	if !ok {
		return
	}
	b, err := a.svc.Bill(r.Context(), p.BusinessID, id, outlets)
	purchasingWrite(w, r, http.StatusOK, toGenBill(b, true), err)
}

func (a apiWithPurchasing) PostPurchasingBillsBillIdPayments(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostPurchasingBillsBillIdPaymentsParams) {
	p, outlets, ok := purchasingCaller(w, r)
	if !ok {
		return
	}
	var in gen.PostPurchasingBillsBillIdPaymentsJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	b, err := a.svc.Pay(r.Context(), p.BusinessID, id, purchasing.PaymentInput{
		ID: in.Id, Amount: in.Amount, Method: string(in.Method), PaidAt: in.PaidAt, Note: stockStr(in.Note),
	}, outlets, purchasingActor(p))
	purchasingWrite(w, r, http.StatusCreated, toGenBill(b, true), err)
}

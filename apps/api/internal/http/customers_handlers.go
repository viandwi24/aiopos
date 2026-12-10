package http

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	customers "pos/api/internal/core/customers/api"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/httpx"
)

// customersHandlers serves customers and kasbon for the admin (CORE-30, CORE-20). Who may call is the
// route policy's; the limit and write-off rights, scope and validation are the service's.
type customersHandlers struct {
	svc customers.Service
}

// apiWithCustomers puts the customer handlers over the rest of the API (see apiWithAuth).
type apiWithCustomers struct {
	gen.ServerInterface
	*customersHandlers
}

func (h *customersHandlers) actor(w http.ResponseWriter, r *http.Request) (uuid.UUID, customers.Actor, bool) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.Kind != auth.KindUser {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return uuid.Nil, customers.Actor{}, false
	}
	return p.BusinessID, customers.Actor{MembershipID: p.MembershipID, UserID: p.UserID, Perms: p.Perms, Scope: p.Scope}, true
}

func (h *customersHandlers) write(w http.ResponseWriter, r *http.Request, status int, body any, err error) {
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, status, body)
}

// --- JSON shapes (docs/architecture/openapi.yaml: Customer, CustomerDetail, Receivable, Repayment) ---

type customerJSON struct {
	ID              uuid.UUID  `json:"id"`
	Name            string     `json:"name"`
	Phone           *string    `json:"phone"`
	Note            *string    `json:"note"`
	Address         *string    `json:"address"`
	ReceivableLimit *int64     `json:"receivable_limit"`
	PhoneConflict   *string    `json:"phone_conflict"`
	Outstanding     int64      `json:"outstanding"`
	NextDueDate     *string    `json:"next_due_date"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
	ArchivedAt      *time.Time `json:"archived_at"`
	MemberCardAt    *time.Time `json:"member_card_issued_at,omitempty"`
}

type customerOrderJSON struct {
	ID        uuid.UUID  `json:"id"`
	Number    string     `json:"number"`
	Status    string     `json:"status"`
	Total     int64      `json:"total"`
	OutletID  uuid.UUID  `json:"outlet_id"`
	CreatedAt time.Time  `json:"created_at"`
	ClosedAt  *time.Time `json:"closed_at"`
}

type customerDetailJSON struct {
	customerJSON
	Receivables []receivableJSON    `json:"receivables"`
	Orders      []customerOrderJSON `json:"orders"`
}

type repaymentJSON struct {
	ID         uuid.UUID  `json:"id"`
	MethodCode string     `json:"method_code"`
	Amount     int64      `json:"amount"`
	Tendered   *int64     `json:"tendered"`
	ChangeDue  *int64     `json:"change_due"`
	Reference  *string    `json:"reference"`
	OutletID   uuid.UUID  `json:"outlet_id"`
	DeviceID   *uuid.UUID `json:"device_id"`
	ShiftID    *uuid.UUID `json:"shift_id"`
	CreatedBy  *uuid.UUID `json:"created_by"`
	CreatedAt  time.Time  `json:"created_at"`
}

type receivableJSON struct {
	ID               uuid.UUID       `json:"id"`
	CustomerID       uuid.UUID       `json:"customer_id"`
	CustomerName     string          `json:"customer_name"`
	OrderID          uuid.UUID       `json:"order_id"`
	OrderNumber      string          `json:"order_number"`
	OutletID         uuid.UUID       `json:"outlet_id"`
	Amount           int64           `json:"amount"`
	Paid             int64           `json:"paid"`
	Outstanding      int64           `json:"outstanding"`
	DueDate          string          `json:"due_date"`
	Status           string          `json:"status"`
	OverLimit        bool            `json:"over_limit"`
	DaysOverdue      int             `json:"days_overdue"`
	CreatedAt        time.Time       `json:"created_at"`
	WrittenOffAmount *int64          `json:"written_off_amount"`
	WrittenOffReason *string         `json:"written_off_reason"`
	WrittenOffBy     *uuid.UUID      `json:"written_off_by"`
	WrittenOffAt     *time.Time      `json:"written_off_at"`
	Payments         []repaymentJSON `json:"payments,omitempty"`
}

func dateString(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.Format(time.DateOnly)
	return &s
}

func toCustomerJSON(c customers.Customer) customerJSON {
	return customerJSON{
		ID: c.ID, Name: c.Name, Phone: c.Phone, Note: c.Note, Address: c.Address, ReceivableLimit: c.ReceivableLimit, PhoneConflict: c.PhoneConflict,
		Outstanding: c.Outstanding, NextDueDate: dateString(c.NextDueDate), CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt, ArchivedAt: c.ArchivedAt, MemberCardAt: c.MemberCardAt,
	}
}

func toReceivableJSON(r customers.Receivable) receivableJSON {
	out := receivableJSON{
		ID: r.ID, CustomerID: r.CustomerID, CustomerName: r.CustomerName, OrderID: r.OrderID, OrderNumber: r.OrderNumber,
		OutletID: r.OutletID, Amount: r.Amount, Paid: r.Paid, Outstanding: r.Outstanding, DueDate: r.DueDate.Format(time.DateOnly),
		Status: r.Status, OverLimit: r.OverLimit, DaysOverdue: r.DaysOverdue, CreatedAt: r.CreatedAt,
		WrittenOffAmount: r.WrittenOffAmount, WrittenOffReason: r.WrittenOffReason, WrittenOffBy: r.WrittenOffBy, WrittenOffAt: r.WrittenOffAt,
	}
	if r.Payments != nil {
		out.Payments = make([]repaymentJSON, 0, len(r.Payments))
		for _, p := range r.Payments {
			out.Payments = append(out.Payments, repaymentJSON{
				ID: p.ID, MethodCode: p.MethodCode, Amount: p.Amount, Tendered: p.Tendered, ChangeDue: p.ChangeDue, Reference: p.Reference,
				OutletID: p.OutletID, DeviceID: p.DeviceID, ShiftID: p.ShiftID, CreatedBy: p.CreatedBy, CreatedAt: p.CreatedAt,
			})
		}
	}
	return out
}

func customerCursor(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func isTrue(b *bool) bool { return b != nil && *b }

// --- customers ---

func (a apiWithCustomers) GetCustomers(w http.ResponseWriter, r *http.Request, params gen.GetCustomersParams) {
	biz, _, ok := a.actor(w, r)
	if !ok {
		return
	}
	f := customers.CustomerFilter{WithDebt: isTrue(params.WithDebt), PhoneConflicts: isTrue(params.PhoneConflicts), IncludeArchived: isTrue(params.IncludeArchived)}
	if params.Q != nil {
		f.Query = *params.Q
	}
	if params.Cursor != nil {
		f.Cursor = *params.Cursor
	}
	if params.Limit != nil {
		f.Limit = *params.Limit
	}
	page, err := a.svc.ListCustomers(r.Context(), biz, f)
	items := make([]customerJSON, 0, len(page.Items))
	for _, c := range page.Items {
		items = append(items, toCustomerJSON(c))
	}
	a.write(w, r, http.StatusOK, map[string]any{"items": items, "next_cursor": customerCursor(page.NextCursor)}, err)
}

func (a apiWithCustomers) PostCustomers(w http.ResponseWriter, r *http.Request, _ gen.PostCustomersParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	var in gen.CustomerCreate
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	c, err := a.svc.CreateCustomer(r.Context(), biz, customers.CustomerInput{
		ID: (*uuid.UUID)(in.Id), Name: in.Name, Phone: in.Phone, Note: in.Note, ReceivableLimit: (*int64)(in.ReceivableLimit),
	}, by)
	a.write(w, r, http.StatusCreated, toCustomerJSON(c), err)
}

func (a apiWithCustomers) GetCustomersCustomerId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.GetCustomersCustomerIdParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	d, err := a.svc.GetCustomer(r.Context(), biz, id, by)
	out := customerDetailJSON{customerJSON: toCustomerJSON(d.Customer), Receivables: []receivableJSON{}, Orders: []customerOrderJSON{}}
	for _, rc := range d.Receivables {
		out.Receivables = append(out.Receivables, toReceivableJSON(rc))
	}
	for _, o := range d.Orders {
		out.Orders = append(out.Orders, customerOrderJSON{ID: o.ID, Number: o.Number, Status: o.Status, Total: o.Total, OutletID: o.OutletID, CreatedAt: o.CreatedAt, ClosedAt: o.ClosedAt})
	}
	a.write(w, r, http.StatusOK, out, err)
}

// PatchCustomersCustomerId reads the body itself: an absent field is left alone, while null clears
// phone, note or the limit.
func (a apiWithCustomers) PatchCustomersCustomerId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PatchCustomersCustomerIdParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	var raw map[string]json.RawMessage
	if err := decode(r, &raw); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	var in gen.CustomerPatch
	body, _ := json.Marshal(raw)
	if err := json.Unmarshal(body, &in); err != nil {
		httpx.WriteProblem(w, r, apperr.ErrBadRequest.WithDetail("Isi permintaan tidak sesuai."))
		return
	}
	p := customers.CustomerPatch{Name: in.Name, Restore: isTrue(in.Restore)}
	empty := ""
	if v, ok := raw["phone"]; ok {
		p.Phone = in.Phone
		if string(v) == "null" {
			p.Phone = &empty
		}
	}
	if v, ok := raw["note"]; ok {
		p.Note = in.Note
		if string(v) == "null" {
			p.Note = &empty
		}
	}
	if v, ok := raw["receivable_limit"]; ok {
		if string(v) == "null" {
			p.ClearLimit = true
		} else {
			p.ReceivableLimit = (*int64)(in.ReceivableLimit)
		}
	}
	c, err := a.svc.UpdateCustomer(r.Context(), biz, id, p, by)
	a.write(w, r, http.StatusOK, toCustomerJSON(c), err)
}

func (a apiWithCustomers) PostCustomersCustomerIdArchive(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostCustomersCustomerIdArchiveParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	c, err := a.svc.ArchiveCustomer(r.Context(), biz, id, by)
	a.write(w, r, http.StatusOK, toCustomerJSON(c), err)
}

// --- receivables ---

func (a apiWithCustomers) GetReceivables(w http.ResponseWriter, r *http.Request, params gen.GetReceivablesParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	f := customers.ReceivableFilter{CustomerID: (*uuid.UUID)(params.CustomerId), Overdue: isTrue(params.Overdue), OutletID: (*uuid.UUID)(params.OutletId)}
	if params.Status != nil {
		f.Status = string(*params.Status)
	}
	if params.DueOnOrBefore != nil {
		t := params.DueOnOrBefore.Time
		f.DueOnOrBefore = &t
	}
	if params.Cursor != nil {
		f.Cursor = *params.Cursor
	}
	if params.Limit != nil {
		f.Limit = *params.Limit
	}
	page, err := a.svc.ListReceivables(r.Context(), biz, f, by)
	items := make([]receivableJSON, 0, len(page.Items))
	for _, rc := range page.Items {
		items = append(items, toReceivableJSON(rc))
	}
	a.write(w, r, http.StatusOK, map[string]any{
		"items": items, "next_cursor": customerCursor(page.NextCursor), "as_of": page.AsOf.Format(time.DateOnly),
	}, err)
}

func (a apiWithCustomers) GetReceivablesReceivableId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.GetReceivablesReceivableIdParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	rc, err := a.svc.GetReceivable(r.Context(), biz, id, by)
	a.write(w, r, http.StatusOK, toReceivableJSON(rc), err)
}

func (a apiWithCustomers) PostReceivablesReceivableIdPayments(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostReceivablesReceivableIdPaymentsParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	var in gen.PostReceivablesReceivableIdPaymentsJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	rc, err := a.svc.Repay(r.Context(), biz, id, customers.RepaymentInput{
		ID: (*uuid.UUID)(in.Id), MethodCode: in.MethodCode, Amount: int64(in.Amount), Reference: in.Reference,
	}, by)
	a.write(w, r, http.StatusOK, toReceivableJSON(rc), err)
}

func (a apiWithCustomers) PostReceivablesReceivableIdWriteOff(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostReceivablesReceivableIdWriteOffParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	var in gen.PostReceivablesReceivableIdWriteOffJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	rc, err := a.svc.WriteOff(r.Context(), biz, id, in.Reason, by)
	a.write(w, r, http.StatusOK, toReceivableJSON(rc), err)
}

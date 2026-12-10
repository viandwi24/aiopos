package customers

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/customers/api"
	"pos/api/internal/core/customers/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/events"
	"pos/api/internal/platform/tenant"
)

// Audit actions (CORE-35).
const (
	AuditCustomerCreated   = "customer.created"
	AuditCustomerUpdated   = "customer.updated"
	AuditCustomerArchived  = "customer.archived"
	AuditRepaid            = "receivable.repaid"
	AuditCustomersImported = "customers.imported"
	AuditCustomersExported = "customers.exported"
	AuditWrittenOff        = "receivable.written_off"
)

// Service implements api.Service.
type Service struct {
	run *tenant.Runner
	now func() time.Time
}

var _ api.Service = (*Service)(nil)
var _ api.Transfer = (*Service)(nil)

// New returns the customers service.
func New(run *tenant.Runner) *Service { return &Service{run: run, now: time.Now} }

func badRequest(format string, args ...any) error {
	return apperr.New(apperr.KindUnprocessable, "validation_failed", "Data tidak valid").WithDetail(format, args...)
}

func pageSize(n int) int32 {
	switch {
	case n <= 0:
		return api.DefaultPage
	case n > api.MaxPage:
		return api.MaxPage
	}
	return int32(n)
}

type cursor struct {
	S  string    `json:"s"`
	ID uuid.UUID `json:"i"`
}

func encodeCursor(s string, id uuid.UUID) string {
	raw, _ := json.Marshal(cursor{S: s, ID: id})
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeCursor(s string) (cursor, error) {
	var c cursor
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || json.Unmarshal(raw, &c) != nil {
		return c, apperr.New(apperr.KindBadRequest, "invalid_cursor", "Cursor tidak valid")
	}
	return c, nil
}

func (s *Service) audit(ctx context.Context, q *store.Queries, businessID uuid.UUID, by api.Actor, action, target string, id uuid.UUID, data map[string]any) error {
	raw, _ := json.Marshal(data)
	return q.InsertAuditLog(ctx, store.InsertAuditLogParams{
		BusinessID: businessID, ActorMembershipID: nullUUID(by.MembershipID), ActorUserID: nullUUID(by.UserID),
		Action: action, TargetType: pgtype.Text{String: target, Valid: true}, TargetID: nullUUID(id), Data: raw,
	})
}

func (s *Service) today(ctx context.Context, q *store.Queries, businessID uuid.UUID) (time.Time, error) {
	tz, err := q.BusinessTimezone(ctx, businessID)
	if err != nil {
		return time.Time{}, fmt.Errorf("business timezone: %w", err)
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	n := s.now().In(loc)
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC), nil
}

// --- customers ---

// ListCustomers implements api.Service.
func (s *Service) ListCustomers(ctx context.Context, businessID uuid.UUID, f api.CustomerFilter) (api.CustomerPage, error) {
	limit := pageSize(f.Limit)
	params := store.SearchCustomersParams{
		BusinessID: businessID, IncludeArchived: f.IncludeArchived, WithDebt: f.WithDebt,
		PhoneConflicts: f.PhoneConflicts, MaxRows: limit + 1,
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		if utf8.RuneCountInString(q) > 80 {
			return api.CustomerPage{}, badRequest("q paling panjang 80 karakter.")
		}
		// LIKE wildcards are searched as they are.
		esc := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(strings.ToLower(q))
		params.NamePart = pgtype.Text{String: esc, Valid: true}
		var digits strings.Builder
		for _, r := range q {
			if r >= '0' && r <= '9' {
				digits.WriteRune(r)
			}
		}
		if d := digits.String(); len(d) >= 3 {
			if strings.HasPrefix(d, "62") {
				d = "0" + d[2:]
			}
			params.PhonePart = pgtype.Text{String: d, Valid: true}
		}
	}
	if f.Cursor != "" {
		c, err := decodeCursor(f.Cursor)
		if err != nil {
			return api.CustomerPage{}, err
		}
		params.AfterName, params.AfterID = pgtype.Text{String: c.S, Valid: true}, c.ID
	}
	var page api.CustomerPage
	err := s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := store.New(tx).SearchCustomers(ctx, params)
		if err != nil {
			return fmt.Errorf("search customers: %w", err)
		}
		if len(rows) > int(limit) {
			rows = rows[:limit]
			last := rows[len(rows)-1]
			page.NextCursor = encodeCursor(strings.ToLower(last.Name), last.ID)
		}
		page.Items = make([]api.Customer, 0, len(rows))
		for _, r := range rows {
			page.Items = append(page.Items, api.Customer{
				ID: r.ID, Name: r.Name, Phone: textPtr(r.Phone), Note: textPtr(r.Note), ReceivableLimit: int8Ptr(r.ReceivableLimit),
				PhoneConflict: textPtr(r.PhoneConflict), Outstanding: r.Outstanding, NextDueDate: datePtr(r.NextDueDate),
				CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, ArchivedAt: r.ArchivedAt,
			})
		}
		return nil
	})
	return page, err
}

func getCustomer(ctx context.Context, q *store.Queries, businessID, id uuid.UUID) (api.Customer, error) {
	r, err := q.GetCustomer(ctx, store.GetCustomerParams{BusinessID: businessID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return api.Customer{}, api.ErrCustomerNotFound
	}
	if err != nil {
		return api.Customer{}, fmt.Errorf("get customer %s: %w", id, err)
	}
	return api.Customer{
		ID: r.ID, Name: r.Name, Phone: textPtr(r.Phone), Note: textPtr(r.Note), Address: textPtr(r.Address), ReceivableLimit: int8Ptr(r.ReceivableLimit),
		PhoneConflict: textPtr(r.PhoneConflict), Outstanding: r.Outstanding, NextDueDate: datePtr(r.NextDueDate),
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, ArchivedAt: r.ArchivedAt, MemberCardAt: r.MemberTokenSetAt,
	}, nil
}

// GetCustomer implements api.Service.
func (s *Service) GetCustomer(ctx context.Context, businessID, id uuid.UUID, by api.Actor) (api.CustomerDetail, error) {
	var out api.CustomerDetail
	err := s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		c, err := getCustomer(ctx, q, businessID, id)
		if err != nil {
			return err
		}
		out.Customer = c
		asOf, err := s.today(ctx, q, businessID)
		if err != nil {
			return err
		}
		recs, err := q.ReceivablesOfCustomer(ctx, store.ReceivablesOfCustomerParams{BusinessID: businessID, CustomerID: id, MaxRows: 200})
		if err != nil {
			return fmt.Errorf("receivables of customer: %w", err)
		}
		out.Receivables = make([]api.Receivable, 0, len(recs))
		for _, r := range recs {
			if !by.Scope.Allows(r.OutletID) {
				continue
			}
			out.Receivables = append(out.Receivables, receivable(r.ID, id, c.Name, r.OrderID, r.OrderNumber, r.OutletID,
				r.Amount, r.PaidAmount, r.DueDate, r.Status, r.OverLimit, r.CreatedAt, r.WrittenOffAmount, asOf))
		}
		orders, err := q.RecentOrdersOfCustomer(ctx, store.RecentOrdersOfCustomerParams{BusinessID: businessID, CustomerID: nullUUID(id), MaxRows: 50})
		if err != nil {
			return fmt.Errorf("orders of customer: %w", err)
		}
		out.Orders = make([]api.OrderRef, 0, len(orders))
		for _, o := range orders {
			if !by.Scope.Allows(o.OutletID) {
				continue
			}
			out.Orders = append(out.Orders, api.OrderRef{ID: o.ID, Number: o.Number, Status: o.Status, Total: o.Total, OutletID: o.OutletID, CreatedAt: o.CreatedAt, ClosedAt: o.ClosedAt})
		}
		return nil
	})
	return out, err
}

func checkLimit(v int64) error {
	if v < 0 || v > api.MaxMoney {
		return badRequest("receivable_limit harus 0 sampai %d.", api.MaxMoney)
	}
	return nil
}

// CreateCustomer implements api.Service.
func (s *Service) CreateCustomer(ctx context.Context, businessID uuid.UUID, in api.CustomerInput, by api.Actor) (api.Customer, error) {
	name, ok := cleanName(in.Name)
	if !ok {
		return api.Customer{}, badRequest("Nama wajib dan paling panjang %d karakter.", api.MaxNameLen)
	}
	var phone, note pgtype.Text
	if in.Phone != nil && strings.TrimSpace(*in.Phone) != "" {
		p, ok := NormalizePhone(*in.Phone)
		if !ok {
			return api.Customer{}, badRequest("Nomor HP tidak valid.")
		}
		phone = pgtype.Text{String: p, Valid: true}
	}
	if in.Note != nil {
		if note, ok = cleanNote(*in.Note); !ok {
			return api.Customer{}, badRequest("Catatan paling panjang %d karakter.", api.MaxNoteLen)
		}
	}
	var limit pgtype.Int8
	if in.ReceivableLimit != nil {
		if !by.Perms.Has(auth.ReceivableOverLimit) {
			return api.Customer{}, api.ErrLimitForbidden
		}
		if err := checkLimit(*in.ReceivableLimit); err != nil {
			return api.Customer{}, err
		}
		limit = pgtype.Int8{Int64: *in.ReceivableLimit, Valid: true}
	}
	id := uuid.Nil
	if in.ID != nil {
		id = *in.ID
	}
	if id == uuid.Nil {
		var err error
		if id, err = uuid.NewV7(); err != nil {
			return api.Customer{}, err
		}
	}
	var out api.Customer
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		if phone.Valid {
			if _, err := q.PhoneOwner(ctx, store.PhoneOwnerParams{BusinessID: businessID, Phone: phone, ID: id}); err == nil {
				return api.ErrPhoneTaken
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		now := s.now().UTC()
		ft := fieldTimes{"name": now, "phone": now, "note": now}
		n, err := q.InsertCustomer(ctx, store.InsertCustomerParams{
			ID: id, BusinessID: businessID, Name: name, Phone: phone, Note: note, ReceivableLimit: limit,
			FieldAt: ft.json(), CreatedBy: nullUUID(by.MembershipID), CreatedAt: now,
		})
		if err != nil {
			return fmt.Errorf("insert customer: %w", err)
		}
		if n == 0 {
			if c, err := getCustomer(ctx, q, businessID, id); err == nil && c.Name == name {
				out = c // the same request again (client id): nothing new
				return nil
			}
			return api.ErrCustomerIDTaken
		}
		if out, err = getCustomer(ctx, q, businessID, id); err != nil {
			return err
		}
		if err := s.audit(ctx, q, businessID, by, AuditCustomerCreated, "customer", id, map[string]any{"receivable_limit": in.ReceivableLimit}); err != nil {
			return err
		}
		return api.Changed(ctx, tx, businessID, api.EntityCustomer, id, "upsert")
	})
	return out, err
}

// UpdateCustomer implements api.Service.
func (s *Service) UpdateCustomer(ctx context.Context, businessID, id uuid.UUID, p api.CustomerPatch, by api.Actor) (api.Customer, error) {
	if (p.ReceivableLimit != nil || p.ClearLimit) && !by.Perms.Has(auth.ReceivableOverLimit) {
		return api.Customer{}, api.ErrLimitForbidden
	}
	if p.ReceivableLimit != nil {
		if err := checkLimit(*p.ReceivableLimit); err != nil {
			return api.Customer{}, err
		}
	}
	var out api.Customer
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		cur, err := q.LockCustomer(ctx, store.LockCustomerParams{BusinessID: businessID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrCustomerNotFound
		}
		if err != nil {
			return err
		}
		now := s.now().UTC()
		ft := readFieldTimes(cur.FieldAt)
		upd := store.UpdateCustomerParams{
			Name: cur.Name, Phone: cur.Phone, Note: cur.Note, ReceivableLimit: cur.ReceivableLimit,
			PhoneConflict: cur.PhoneConflict, ArchivedAt: cur.ArchivedAt, BusinessID: businessID, ID: id,
		}
		changed := map[string]any{}
		if p.Name != nil {
			name, ok := cleanName(*p.Name)
			if !ok {
				return badRequest("Nama wajib dan paling panjang %d karakter.", api.MaxNameLen)
			}
			upd.Name, ft["name"], changed["name"] = name, now, true
		}
		if p.Note != nil {
			note, ok := cleanNote(*p.Note)
			if !ok {
				return badRequest("Catatan paling panjang %d karakter.", api.MaxNoteLen)
			}
			upd.Note, ft["note"], changed["note"] = note, now, true
		}
		if p.Phone != nil {
			var phone pgtype.Text
			if strings.TrimSpace(*p.Phone) != "" {
				ph, ok := NormalizePhone(*p.Phone)
				if !ok {
					return badRequest("Nomor HP tidak valid.")
				}
				phone = pgtype.Text{String: ph, Valid: true}
				if _, err := q.PhoneOwner(ctx, store.PhoneOwnerParams{BusinessID: businessID, Phone: phone, ID: id}); err == nil {
					return api.ErrPhoneTaken
				} else if !errors.Is(err, pgx.ErrNoRows) {
					return err
				}
			}
			// Setting the phone decides a pending conflict either way.
			upd.Phone, upd.PhoneConflict, ft["phone"], changed["phone"] = phone, pgtype.Text{}, now, true
		}
		if p.ClearLimit {
			upd.ReceivableLimit = pgtype.Int8{}
			changed["receivable_limit"] = nil
		} else if p.ReceivableLimit != nil {
			upd.ReceivableLimit = pgtype.Int8{Int64: *p.ReceivableLimit, Valid: true}
			changed["receivable_limit"] = *p.ReceivableLimit
		}
		if p.Restore && cur.ArchivedAt != nil {
			upd.ArchivedAt = nil
			changed["restored"] = true
		}
		upd.FieldAt = ft.json()
		if err := q.UpdateCustomer(ctx, upd); err != nil {
			return fmt.Errorf("update customer %s: %w", id, err)
		}
		if err := s.audit(ctx, q, businessID, by, AuditCustomerUpdated, "customer", id, changed); err != nil {
			return err
		}
		if err := api.Changed(ctx, tx, businessID, api.EntityCustomer, id, "upsert"); err != nil {
			return err
		}
		out, err = getCustomer(ctx, q, businessID, id)
		return err
	})
	return out, err
}

// ArchiveCustomer implements api.Service. The customer leaves the tablets (archive); sales and
// kasbon stay as they are.
func (s *Service) ArchiveCustomer(ctx context.Context, businessID, id uuid.UUID, by api.Actor) (api.Customer, error) {
	var out api.Customer
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		cur, err := q.LockCustomer(ctx, store.LockCustomerParams{BusinessID: businessID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrCustomerNotFound
		}
		if err != nil {
			return err
		}
		if cur.ArchivedAt == nil {
			now := s.now().UTC()
			if err := q.UpdateCustomer(ctx, store.UpdateCustomerParams{
				Name: cur.Name, Phone: cur.Phone, Note: cur.Note, ReceivableLimit: cur.ReceivableLimit,
				PhoneConflict: cur.PhoneConflict, FieldAt: cur.FieldAt, ArchivedAt: &now, BusinessID: businessID, ID: id,
			}); err != nil {
				return fmt.Errorf("archive customer %s: %w", id, err)
			}
			if err := s.audit(ctx, q, businessID, by, AuditCustomerArchived, "customer", id, map[string]any{}); err != nil {
				return err
			}
			if err := api.Changed(ctx, tx, businessID, api.EntityCustomer, id, "archive"); err != nil {
				return err
			}
		}
		out, err = getCustomer(ctx, q, businessID, id)
		return err
	})
	return out, err
}

// --- receivables ---

func receivable(id, customer uuid.UUID, customerName string, order uuid.UUID, number string, outlet uuid.UUID,
	amount, paid int64, due pgtype.Date, status string, overLimit bool, created time.Time, writtenOff pgtype.Int8, asOf time.Time) api.Receivable {
	r := api.Receivable{
		ID: id, CustomerID: customer, CustomerName: customerName, OrderID: order, OrderNumber: number, OutletID: outlet,
		Amount: amount, Paid: paid, DueDate: due.Time, Status: status, OverLimit: overLimit, CreatedAt: created,
		WrittenOffAmount: int8Ptr(writtenOff),
	}
	if status == "open" {
		r.Outstanding = amount - paid
		r.DaysOverdue = daysOverdue(due.Time, asOf)
	}
	return r
}

// ListReceivables implements api.Service.
func (s *Service) ListReceivables(ctx context.Context, businessID uuid.UUID, f api.ReceivableFilter, by api.Actor) (api.ReceivablePage, error) {
	switch f.Status {
	case "", "open", "paid", "written_off":
	default:
		return api.ReceivablePage{}, badRequest("status harus open, paid, atau written_off.")
	}
	outlets, err := by.Scope.Filter(f.OutletID)
	if err != nil {
		return api.ReceivablePage{}, err
	}
	limit := pageSize(f.Limit)
	params := store.ListReceivablesParams{BusinessID: businessID, OutletIds: outlets, MaxRows: limit + 1}
	if f.Status != "" {
		params.Status = pgtype.Text{String: f.Status, Valid: true}
	}
	if f.CustomerID != nil {
		params.CustomerID = nullUUID(*f.CustomerID)
	}
	if f.Cursor != "" {
		c, err := decodeCursor(f.Cursor)
		if err != nil {
			return api.ReceivablePage{}, err
		}
		t, ok := api.ParseDate(c.S)
		if !ok {
			return api.ReceivablePage{}, apperr.New(apperr.KindBadRequest, "invalid_cursor", "Cursor tidak valid")
		}
		params.AfterDue, params.AfterID = api.Date(t), c.ID
	}
	var page api.ReceivablePage
	err = s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		asOf, err := s.today(ctx, q, businessID)
		if err != nil {
			return err
		}
		page.AsOf = asOf
		switch {
		case f.Overdue:
			params.DueOnOrBefore = api.Date(asOf.AddDate(0, 0, -1))
			if !params.Status.Valid {
				params.Status = pgtype.Text{String: "open", Valid: true}
			}
		case f.DueOnOrBefore != nil:
			params.DueOnOrBefore = api.Date(*f.DueOnOrBefore)
		}
		rows, err := q.ListReceivables(ctx, params)
		if err != nil {
			return fmt.Errorf("list receivables: %w", err)
		}
		if len(rows) > int(limit) {
			rows = rows[:limit]
			last := rows[len(rows)-1]
			page.NextCursor = encodeCursor(last.DueDate.Time.Format(time.DateOnly), last.ID)
		}
		page.Items = make([]api.Receivable, 0, len(rows))
		for _, r := range rows {
			page.Items = append(page.Items, receivable(r.ID, r.CustomerID, r.CustomerName, r.OrderID, r.OrderNumber, r.OutletID,
				r.Amount, r.PaidAmount, r.DueDate, r.Status, r.OverLimit, r.CreatedAt, r.WrittenOffAmount, asOf))
		}
		return nil
	})
	return page, err
}

func (s *Service) detail(ctx context.Context, q *store.Queries, businessID, id uuid.UUID, by api.Actor) (api.Receivable, error) {
	r, err := q.GetReceivable(ctx, store.GetReceivableParams{BusinessID: businessID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return api.Receivable{}, api.ErrReceivableNotFound
	}
	if err != nil {
		return api.Receivable{}, fmt.Errorf("get receivable %s: %w", id, err)
	}
	if !by.Scope.Allows(r.OutletID) {
		return api.Receivable{}, api.ErrReceivableNotFound
	}
	asOf, err := s.today(ctx, q, businessID)
	if err != nil {
		return api.Receivable{}, err
	}
	out := receivable(r.ID, r.CustomerID, r.CustomerName, r.OrderID, r.OrderNumber, r.OutletID, r.Amount, r.PaidAmount,
		r.DueDate, r.Status, r.OverLimit, r.CreatedAt, r.WrittenOffAmount, asOf)
	out.WrittenOffReason, out.WrittenOffBy, out.WrittenOffAt = textPtr(r.WrittenOffReason), nullPtr(r.WrittenOffBy), r.WrittenOffAt
	pays, err := q.RepaymentsOf(ctx, store.RepaymentsOfParams{BusinessID: businessID, ReceivableID: nullUUID(id)})
	if err != nil {
		return api.Receivable{}, fmt.Errorf("repayments of %s: %w", id, err)
	}
	out.Payments = make([]api.Repayment, 0, len(pays))
	for _, p := range pays {
		out.Payments = append(out.Payments, api.Repayment{
			ID: p.ID, MethodCode: p.MethodCode, Amount: p.Amount, Tendered: int8Ptr(p.Tendered), ChangeDue: int8Ptr(p.ChangeDue),
			Reference: textPtr(p.Reference), OutletID: p.OutletID, DeviceID: nullPtr(p.DeviceID), ShiftID: nullPtr(p.ShiftID),
			CreatedBy: nullPtr(p.CreatedBy), CreatedAt: p.CreatedAt,
		})
	}
	return out, nil
}

// GetReceivable implements api.Service.
func (s *Service) GetReceivable(ctx context.Context, businessID, id uuid.UUID, by api.Actor) (api.Receivable, error) {
	var out api.Receivable
	err := s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		out, err = s.detail(ctx, store.New(tx), businessID, id, by)
		return err
	})
	return out, err
}

// Repay implements api.Service. The admin has no cash drawer: a cash repayment recorded here is
// money the owner holds, not drawer cash (no shift). At most the outstanding; the id makes a
// retried request write nothing new.
func (s *Service) Repay(ctx context.Context, businessID, id uuid.UUID, in api.RepaymentInput, by api.Actor) (api.Receivable, error) {
	if in.Amount <= 0 || in.Amount > api.MaxMoney {
		return api.Receivable{}, badRequest("Nominal harus lebih dari 0.")
	}
	var ref pgtype.Text
	if in.Reference != nil {
		r := strings.TrimSpace(*in.Reference)
		if utf8.RuneCountInString(r) > api.MaxReferenceLen {
			return api.Receivable{}, badRequest("Nomor referensi paling panjang %d karakter.", api.MaxReferenceLen)
		}
		ref = pgtype.Text{String: r, Valid: r != ""}
	}
	payID := uuid.Nil
	if in.ID != nil {
		payID = *in.ID
	}
	if payID == uuid.Nil {
		var err error
		if payID, err = uuid.NewV7(); err != nil {
			return api.Receivable{}, err
		}
	}
	var out api.Receivable
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		mt, err := q.GetMethod(ctx, store.GetMethodParams{BusinessID: businessID, Code: in.MethodCode})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && mt.Kind != "cash" && mt.Kind != "manual") {
			return api.ErrUnsupportedMethod
		}
		if err != nil {
			return err
		}
		if prev, err := q.GetPaymentTarget(ctx, store.GetPaymentTargetParams{BusinessID: businessID, ID: payID}); err == nil {
			if prev.ReceivableID.Valid && prev.ReceivableID.UUID == id && prev.Amount == in.Amount {
				out, err = s.detail(ctx, q, businessID, id, by)
				return err
			}
			return api.ErrPaymentIDTaken
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		rec, err := q.LockReceivable(ctx, store.LockReceivableParams{BusinessID: businessID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !by.Scope.Allows(rec.OutletID)) {
			return api.ErrReceivableNotFound
		}
		if err != nil {
			return err
		}
		if rec.Status != "open" {
			return api.ErrReceivableClosed
		}
		if in.Amount > rec.Amount-rec.PaidAmount {
			return api.ErrRepaymentTooLarge.WithDetail("Sisa kasbon Rp%d.", rec.Amount-rec.PaidAmount)
		}
		var tendered, change pgtype.Int8
		if in.MethodCode == "cash" {
			tendered, change = pgtype.Int8{Int64: in.Amount, Valid: true}, pgtype.Int8{Int64: 0, Valid: true}
		}
		now := s.now().UTC()
		extJSON, _ := json.Marshal(map[string]any{"source": "admin"})
		n, err := q.InsertRepayment(ctx, store.InsertRepaymentParams{
			ID: payID, BusinessID: businessID, OutletID: rec.OutletID, ReceivableID: nullUUID(id),
			MethodCode: in.MethodCode, Amount: in.Amount, Tendered: tendered, ChangeDue: change, Reference: ref,
			CreatedBy: nullUUID(by.MembershipID), CreatedAt: now, Ext: extJSON,
		})
		if err != nil {
			return fmt.Errorf("insert repayment: %w", err)
		}
		if n == 0 {
			return api.ErrPaymentIDTaken
		}
		after, err := q.AddRepaid(ctx, store.AddRepaidParams{Amount: in.Amount, BusinessID: businessID, ID: id})
		if err != nil {
			return fmt.Errorf("repay receivable %s: %w", id, err)
		}
		if err := s.audit(ctx, q, businessID, by, AuditRepaid, "receivable", id, map[string]any{
			"payment_id": payID, "method_code": in.MethodCode, "amount": in.Amount,
		}); err != nil {
			return err
		}
		if err := announceRepayment(ctx, tx, businessID, nullUUID(rec.OutletID), uuid.NullUUID{}, nullUUID(by.MembershipID),
			payID, id, rec.CustomerID, in.MethodCode, in.Amount, rec.Status, after, now); err != nil {
			return err
		}
		out, err = s.detail(ctx, q, businessID, id, by)
		return err
	})
	return out, err
}

// WriteOff implements api.Service (CORE-20 rule 6): the owner closes an open kasbon with a reason.
// What was still owed is kept in written_off_amount; nothing is deleted.
func (s *Service) WriteOff(ctx context.Context, businessID, id uuid.UUID, reason string, by api.Actor) (api.Receivable, error) {
	if !by.Perms.Has(auth.ReceivableWriteOff) {
		return api.Receivable{}, apperr.ErrForbidden
	}
	reason = strings.TrimSpace(reason)
	if reason == "" || utf8.RuneCountInString(reason) > api.MaxReasonLen {
		return api.Receivable{}, badRequest("Alasan wajib dan paling panjang %d karakter.", api.MaxReasonLen)
	}
	var out api.Receivable
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		rec, err := q.LockReceivable(ctx, store.LockReceivableParams{BusinessID: businessID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !by.Scope.Allows(rec.OutletID)) {
			return api.ErrReceivableNotFound
		}
		if err != nil {
			return err
		}
		if rec.Status != "open" {
			return api.ErrReceivableClosed
		}
		if _, err := q.WriteOffReceivable(ctx, store.WriteOffReceivableParams{
			WrittenOffBy: nullUUID(by.MembershipID), Reason: pgtype.Text{String: reason, Valid: true}, BusinessID: businessID, ID: id,
		}); err != nil {
			return fmt.Errorf("write off %s: %w", id, err)
		}
		amount := rec.Amount - rec.PaidAmount
		if err := s.audit(ctx, q, businessID, by, AuditWrittenOff, "receivable", id, map[string]any{"amount": amount, "reason": reason}); err != nil {
			return err
		}
		if err := api.Changed(ctx, tx, businessID, api.EntityReceivable, id, "archive"); err != nil {
			return err
		}
		ev, err := events.New("receivable.written_off", businessID, map[string]any{
			"receivable_id": id, "customer_id": rec.CustomerID, "amount": amount,
		})
		if err != nil {
			return err
		}
		ev.OutletID, ev.ActorID = nullUUID(rec.OutletID), nullUUID(by.MembershipID)
		if err := events.Publish(ctx, tx, ev); err != nil {
			return err
		}
		out, err = s.detail(ctx, q, businessID, id, by)
		return err
	})
	return out, err
}

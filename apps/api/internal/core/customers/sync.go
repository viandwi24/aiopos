package customers

import (
	"context"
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
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/events"
)

// DeviceCustomer is the "customer" entity as a tablet keeps it (schema DeviceCustomer).
type DeviceCustomer struct {
	ID              uuid.UUID `json:"id"`
	Name            string    `json:"name"`
	Phone           *string   `json:"phone"`
	Note            *string   `json:"note"`
	Address         *string   `json:"address"`
	ReceivableLimit *int64    `json:"receivable_limit"`
	// MemberHash is the SHA-256 (hex) of the token on the member card (PAR-23); the tablet hashes a scanned
	// token and compares, offline. Absent when no card was issued. The token itself is never stored.
	MemberHash *string   `json:"member_hash,omitempty"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// DeviceReceivable is the "receivable" entity: an open kasbon (schema DeviceReceivable).
type DeviceReceivable struct {
	ID          uuid.UUID `json:"id"`
	CustomerID  uuid.UUID `json:"customer_id"`
	OrderID     uuid.UUID `json:"order_id"`
	OrderNumber string    `json:"order_number"`
	OutletID    uuid.UUID `json:"outlet_id"`
	Amount      int64     `json:"amount"`
	PaidAmount  int64     `json:"paid_amount"`
	Outstanding int64     `json:"outstanding"`
	DueDate     string    `json:"due_date"`
	CreatedAt   time.Time `json:"created_at"`
}

// CustomerReader serves the "customer" entity: the customers of the business that are not archived
// (an archived one arrives as archive), at most api.MaxDeviceCustomers of them. Above the cap a
// tablet keeps every customer with an open kasbon, then the most recently active (last sale or last
// change) up to the cap; the others are not sent, in a snapshot or in a pull (a customer that leaves
// the cap and changes arrives as archive). The cashier still creates customers offline, and finds
// the others online (docs/specs/customers.md).
func CustomerReader() syncapi.Reader { return customerReader{cap: api.MaxDeviceCustomers} }

// CustomerReaderWithCap is CustomerReader with another cap (tests).
func CustomerReaderWithCap(n int) syncapi.Reader { return customerReader{cap: n} }

type customerReader struct{ cap int }

func deviceCustomer(id uuid.UUID, name string, phone, note, address pgtype.Text, limit pgtype.Int8, member pgtype.Text, at time.Time) (json.RawMessage, error) {
	return json.Marshal(DeviceCustomer{ID: id, Name: name, Phone: textPtr(phone), Note: textPtr(note), Address: textPtr(address), ReceivableLimit: int8Ptr(limit), MemberHash: textPtr(member), UpdatedAt: at})
}

// capped reports whether the business has more customers than a tablet keeps; below the cap the
// plain queries skip ranking every customer.
func (r customerReader) capped(ctx context.Context, q *store.Queries, businessID uuid.UUID) (bool, error) {
	n, err := q.CountDeviceCustomers(ctx, businessID)
	if err != nil {
		return false, fmt.Errorf("count device customers: %w", err)
	}
	return n > int64(r.cap), nil
}

func (r customerReader) Read(ctx context.Context, tx pgx.Tx, d syncapi.Device, ids []uuid.UUID) (map[uuid.UUID]json.RawMessage, error) {
	q := store.New(tx)
	capped, err := r.capped(ctx, q, d.BusinessID)
	if err != nil {
		return nil, err
	}
	var rows []store.DeviceCustomersByIDRow
	if capped {
		got, err := q.DeviceCustomersByIDCapped(ctx, store.DeviceCustomersByIDCappedParams{BusinessID: d.BusinessID, Ids: ids, Cap: int64(r.cap)})
		if err != nil {
			return nil, err
		}
		for _, g := range got {
			rows = append(rows, store.DeviceCustomersByIDRow(g))
		}
	} else if rows, err = q.DeviceCustomersByID(ctx, store.DeviceCustomersByIDParams{BusinessID: d.BusinessID, Ids: ids}); err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]json.RawMessage, len(rows))
	for _, r := range rows {
		raw, err := deviceCustomer(r.ID, r.Name, r.Phone, r.Note, r.Address, r.ReceivableLimit, r.MemberTokenHash, r.UpdatedAt)
		if err != nil {
			return nil, err
		}
		out[r.ID] = raw
	}
	return out, nil
}

func (r customerReader) Snapshot(ctx context.Context, tx pgx.Tx, d syncapi.Device, after uuid.UUID, limit int) ([]syncapi.Item, error) {
	q := store.New(tx)
	capped, err := r.capped(ctx, q, d.BusinessID)
	if err != nil {
		return nil, err
	}
	var rows []store.DeviceCustomersRow
	if capped {
		got, err := q.DeviceCustomersCapped(ctx, store.DeviceCustomersCappedParams{BusinessID: d.BusinessID, After: after, MaxRows: int32(limit), Cap: int64(r.cap)})
		if err != nil {
			return nil, err
		}
		for _, g := range got {
			rows = append(rows, store.DeviceCustomersRow(g))
		}
	} else if rows, err = q.DeviceCustomers(ctx, store.DeviceCustomersParams{BusinessID: d.BusinessID, After: after, MaxRows: int32(limit)}); err != nil {
		return nil, err
	}
	items := make([]syncapi.Item, 0, len(rows))
	for _, r := range rows {
		raw, err := deviceCustomer(r.ID, r.Name, r.Phone, r.Note, r.Address, r.ReceivableLimit, r.MemberTokenHash, r.UpdatedAt)
		if err != nil {
			return nil, err
		}
		items = append(items, syncapi.Item{ID: r.ID, Data: raw})
	}
	return items, nil
}

// ReceivableReader serves the "receivable" entity: open kasbon of the business.
func ReceivableReader() syncapi.Reader { return receivableReader{} }

type receivableReader struct{}

func deviceReceivable(id, customer, order uuid.UUID, number string, outlet uuid.UUID, amount, paid int64, due pgtype.Date, at time.Time) (json.RawMessage, error) {
	return json.Marshal(DeviceReceivable{
		ID: id, CustomerID: customer, OrderID: order, OrderNumber: number, OutletID: outlet,
		Amount: amount, PaidAmount: paid, Outstanding: amount - paid, DueDate: due.Time.Format(time.DateOnly), CreatedAt: at,
	})
}

func (receivableReader) Read(ctx context.Context, tx pgx.Tx, d syncapi.Device, ids []uuid.UUID) (map[uuid.UUID]json.RawMessage, error) {
	rows, err := store.New(tx).DeviceReceivablesByID(ctx, store.DeviceReceivablesByIDParams{BusinessID: d.BusinessID, Ids: ids})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]json.RawMessage, len(rows))
	for _, r := range rows {
		raw, err := deviceReceivable(r.ID, r.CustomerID, r.OrderID, r.OrderNumber, r.OutletID, r.Amount, r.PaidAmount, r.DueDate, r.CreatedAt)
		if err != nil {
			return nil, err
		}
		out[r.ID] = raw
	}
	return out, nil
}

func (receivableReader) Snapshot(ctx context.Context, tx pgx.Tx, d syncapi.Device, after uuid.UUID, limit int) ([]syncapi.Item, error) {
	rows, err := store.New(tx).DeviceReceivables(ctx, store.DeviceReceivablesParams{BusinessID: d.BusinessID, After: after, MaxRows: int32(limit)})
	if err != nil {
		return nil, err
	}
	items := make([]syncapi.Item, 0, len(rows))
	for _, r := range rows {
		raw, err := deviceReceivable(r.ID, r.CustomerID, r.OrderID, r.OrderNumber, r.OutletID, r.Amount, r.PaidAmount, r.DueDate, r.CreatedAt)
		if err != nil {
			return nil, err
		}
		items = append(items, syncapi.Item{ID: r.ID, Data: raw})
	}
	return items, nil
}

func invalid(format string, args ...any) *apperr.Error {
	return apperr.New(apperr.KindUnprocessable, api.RejectInvalidPayload, "Isi mutasi tidak valid").WithDetail(format, args...)
}

// actorOf checks that the actor of a mutation is a member of the business (else the mutation is
// rejected) and flags a disabled member or one without perm.
func actorOf(ctx context.Context, q *store.Queries, d syncapi.Device, m syncapi.Mutation, perm auth.Permission, f *flags) error {
	actor, err := q.GetMember(ctx, store.GetMemberParams{BusinessID: d.BusinessID, ID: m.ActorID, OutletID: d.OutletID})
	if errors.Is(err, pgx.ErrNoRows) {
		return apperr.New(apperr.KindUnprocessable, api.RejectUnknownActor, "Kasir bukan anggota usaha ini").
			WithDetail("actor_id %s tidak dikenal di usaha ini.", m.ActorID)
	}
	if err != nil {
		return err
	}
	if actor.Status != "active" {
		f.add(api.ReviewActorDisabled)
	}
	if !auth.Effective(auth.Role(actor.Role), actor.PermissionsAdd, actor.PermissionsRemove).Has(perm) {
		f.add(api.ReviewActorPermission)
	}
	return nil
}

func verdict(f flags) syncapi.Verdict {
	if len(f) == 0 {
		return syncapi.Verdict{}
	}
	return syncapi.Verdict{NeedsReview: true, Code: f.sorted()[0]}
}

// --- customer.upsert ---

// CustomerUpsert is the handler for api.MutationCustomerUpsert.
//
// Payload {id, name?, phone?, note?}: a new customer needs name; for an existing one only the
// fields present change, each only when this change is newer than the one the field holds
// (offline-sync.md section 5). phone null or "" clears it. A phone held by another customer is not
// stored: it is kept in phone_conflict and the mutation answers needs_review phone_taken.
func CustomerUpsert() syncapi.Handler { return syncapi.HandlerFunc(customerUpsert) }

func customerUpsert(ctx context.Context, tx pgx.Tx, d syncapi.Device, m syncapi.Mutation) (syncapi.Verdict, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(m.Payload, &fields); err != nil || fields == nil {
		return syncapi.Verdict{}, invalid("Payload bukan JSON customer.upsert yang benar.")
	}
	var in struct {
		ID         uuid.UUID `json:"id"`
		BusinessID uuid.UUID `json:"business_id"`
		Name       *string   `json:"name"`
		Phone      *string   `json:"phone"`
		Note       *string   `json:"note"`
	}
	if err := json.Unmarshal(m.Payload, &in); err != nil {
		return syncapi.Verdict{}, invalid("Payload bukan JSON customer.upsert yang benar.")
	}
	if in.ID == uuid.Nil {
		return syncapi.Verdict{}, invalid("id wajib.")
	}
	if in.BusinessID != uuid.Nil && in.BusinessID != d.BusinessID {
		return syncapi.Verdict{}, apperr.New(apperr.KindUnprocessable, api.RejectWrongScope, "Pelanggan bukan milik usaha perangkat ini")
	}
	_, hasName := fields["name"]
	_, hasPhone := fields["phone"]
	_, hasNote := fields["note"]
	var name string
	if hasName {
		if in.Name == nil {
			return syncapi.Verdict{}, invalid("name tidak boleh kosong.")
		}
		var ok bool
		if name, ok = cleanName(*in.Name); !ok {
			return syncapi.Verdict{}, invalid("name wajib dan paling panjang %d karakter.", api.MaxNameLen)
		}
	}
	var phone pgtype.Text
	if hasPhone && in.Phone != nil && strings.TrimSpace(*in.Phone) != "" {
		p, ok := NormalizePhone(*in.Phone)
		if !ok {
			return syncapi.Verdict{}, invalid("phone bukan nomor HP.")
		}
		phone = pgtype.Text{String: p, Valid: true}
	}
	var note pgtype.Text
	if hasNote && in.Note != nil {
		var ok bool
		if note, ok = cleanNote(*in.Note); !ok {
			return syncapi.Verdict{}, invalid("note paling panjang %d karakter.", api.MaxNoteLen)
		}
	}

	q := store.New(tx)
	var f flags
	if err := actorOf(ctx, q, d, m, auth.CustomerManage, &f); err != nil {
		return syncapi.Verdict{}, err
	}
	at := m.CreatedAt
	if at.IsZero() {
		at = time.Now()
	}
	at = at.UTC()

	freePhone := func(id uuid.UUID) (pgtype.Text, pgtype.Text, error) {
		if !phone.Valid {
			return phone, pgtype.Text{}, nil
		}
		_, err := q.PhoneOwner(ctx, store.PhoneOwnerParams{BusinessID: d.BusinessID, Phone: phone, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return phone, pgtype.Text{}, nil
		}
		if err != nil {
			return pgtype.Text{}, pgtype.Text{}, err
		}
		f.add(api.ReviewPhoneTaken)
		return pgtype.Text{}, phone, nil
	}

	cur, err := q.LockCustomer(ctx, store.LockCustomerParams{BusinessID: d.BusinessID, ID: in.ID})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		if !hasName {
			return syncapi.Verdict{}, invalid("Pelanggan baru wajib punya name.")
		}
		ph, conflict, err := freePhone(in.ID)
		if err != nil {
			return syncapi.Verdict{}, err
		}
		ft := fieldTimes{"name": at}
		if hasPhone {
			ft["phone"] = at
		}
		if hasNote {
			ft["note"] = at
		}
		n, err := q.InsertCustomer(ctx, store.InsertCustomerParams{
			ID: in.ID, BusinessID: d.BusinessID, Name: name, Phone: ph, Note: note, PhoneConflict: conflict,
			FieldAt: ft.json(), CreatedBy: nullUUID(m.ActorID), CreatedAt: at,
		})
		if err != nil {
			return syncapi.Verdict{}, fmt.Errorf("insert customer %s: %w", in.ID, err)
		}
		if n == 0 {
			// Not visible above, so either another business has this id or a concurrent push of the
			// same customer just committed (then the next attempt merges into it).
			if _, err := q.GetCustomer(ctx, store.GetCustomerParams{BusinessID: d.BusinessID, ID: in.ID}); err == nil {
				return syncapi.Verdict{}, errors.New("customer inserted concurrently")
			}
			return syncapi.Verdict{}, apperr.New(apperr.KindUnprocessable, api.RejectCustomerIDTaken, "ID pelanggan sudah dipakai")
		}
	case err != nil:
		return syncapi.Verdict{}, err
	default:
		ft := readFieldTimes(cur.FieldAt)
		upd := store.UpdateCustomerParams{
			Name: cur.Name, Phone: cur.Phone, Note: cur.Note, ReceivableLimit: cur.ReceivableLimit,
			PhoneConflict: cur.PhoneConflict, ArchivedAt: cur.ArchivedAt, BusinessID: d.BusinessID, ID: in.ID,
		}
		if hasName && ft.newer("name", at) {
			upd.Name, ft["name"] = name, at
		}
		if hasNote && ft.newer("note", at) {
			upd.Note, ft["note"] = note, at
		}
		if hasPhone && ft.newer("phone", at) && phone != cur.Phone {
			ph, conflict, err := freePhone(in.ID)
			if err != nil {
				return syncapi.Verdict{}, err
			}
			if conflict.Valid {
				upd.PhoneConflict = conflict // the stored phone stays until the admin decides
			} else {
				upd.Phone, upd.PhoneConflict, ft["phone"] = ph, pgtype.Text{}, at
			}
		}
		upd.FieldAt = ft.json()
		if err := q.UpdateCustomer(ctx, upd); err != nil {
			return syncapi.Verdict{}, fmt.Errorf("update customer %s: %w", in.ID, err)
		}
	}
	if err := api.Changed(ctx, tx, d.BusinessID, api.EntityCustomer, in.ID, "upsert"); err != nil {
		return syncapi.Verdict{}, err
	}
	return verdict(f), nil
}

// --- receivable.payment ---

type repaymentIn struct {
	ID           uuid.UUID `json:"id"`
	ReceivableID uuid.UUID `json:"receivable_id"`
	MethodCode   string    `json:"method_code"`
	Amount       int64     `json:"amount"`
	Tendered     *int64    `json:"tendered"`
	ChangeDue    *int64    `json:"change_due"`
	Reference    *string   `json:"reference"`
	CreatedAt    time.Time `json:"created_at"`
}

type repaymentPayload struct {
	CustomerID *uuid.UUID    `json:"customer_id"`
	ShiftID    *uuid.UUID    `json:"shift_id"`
	Payments   []repaymentIn `json:"payments"`
}

// ReceivablePayment is the handler for api.MutationReceivablePayment (CORE-20 rule 3).
//
// Payload {customer_id?, shift_id?, payments: [{id, receivable_id, method_code, amount, tendered?,
// change_due?, reference?, created_at?}]}: one payment per kasbon repaid, partial or full, cash or a
// manual method. Cash goes into the shift of the device (shift_id; a shift the server does not know
// yet is kept in ext.claimed_shift_id, as for sales). The money was taken, so a repayment above
// what is owed (repayment_over) or of a kasbon already closed (receivable_closed) is stored and
// flagged; paid_amount never goes above the kasbon.
func ReceivablePayment() syncapi.Handler { return syncapi.HandlerFunc(receivablePayment) }

func (p *repaymentIn) validate() error {
	if p.ID == uuid.Nil || p.ReceivableID == uuid.Nil {
		return invalid("Pembayaran wajib punya id dan receivable_id.")
	}
	if p.MethodCode == "" || len(p.MethodCode) > 32 {
		return invalid("method_code wajib.")
	}
	if p.Amount <= 0 || p.Amount > api.MaxMoney {
		return invalid("Nominal pembayaran di luar batas.")
	}
	if p.Reference != nil {
		r := strings.TrimSpace(*p.Reference)
		if utf8.RuneCountInString(r) > api.MaxReferenceLen {
			return invalid("Nomor referensi paling panjang %d karakter.", api.MaxReferenceLen)
		}
		p.Reference = &r
		if r == "" {
			p.Reference = nil
		}
	}
	if p.MethodCode == "cash" {
		if p.Tendered == nil || p.ChangeDue == nil || *p.Tendered < 0 || *p.ChangeDue < 0 || *p.Tendered > api.MaxMoney || *p.ChangeDue > api.MaxMoney {
			return invalid("Pembayaran tunai wajib punya tendered dan change_due yang tidak negatif.")
		}
		return nil
	}
	if p.ChangeDue != nil && *p.ChangeDue != 0 {
		return invalid("Kembalian hanya untuk tunai.")
	}
	p.Tendered, p.ChangeDue = nil, nil
	return nil
}

func receivablePayment(ctx context.Context, tx pgx.Tx, d syncapi.Device, m syncapi.Mutation) (syncapi.Verdict, error) {
	var p repaymentPayload
	if err := json.Unmarshal(m.Payload, &p); err != nil {
		return syncapi.Verdict{}, invalid("Payload bukan JSON receivable.payment yang benar.")
	}
	if len(p.Payments) == 0 || len(p.Payments) > api.MaxRepayments {
		return syncapi.Verdict{}, invalid("payments wajib, 1 sampai %d.", api.MaxRepayments)
	}
	seen := map[uuid.UUID]bool{}
	for i := range p.Payments {
		if err := p.Payments[i].validate(); err != nil {
			return syncapi.Verdict{}, fmt.Errorf("payment %d: %w", i, err)
		}
		if seen[p.Payments[i].ID] {
			return syncapi.Verdict{}, invalid("id pembayaran ganda.")
		}
		seen[p.Payments[i].ID] = true
	}

	q := store.New(tx)
	var f flags
	if err := actorOf(ctx, q, d, m, auth.OrderCreate, &f); err != nil {
		return syncapi.Verdict{}, err
	}
	shift := uuid.NullUUID{}
	ext := map[string]any{"mutation_id": m.ID}
	if p.ShiftID != nil {
		if _, err := q.GetShiftOfDevice(ctx, store.GetShiftOfDeviceParams{BusinessID: d.BusinessID, ID: *p.ShiftID, DeviceID: d.ID}); err == nil {
			shift = nullUUID(*p.ShiftID)
		} else if errors.Is(err, pgx.ErrNoRows) {
			ext["claimed_shift_id"] = *p.ShiftID
		} else {
			return syncapi.Verdict{}, err
		}
	}

	methods := map[string]store.GetMethodRow{}
	for _, pay := range p.Payments {
		mt, ok := methods[pay.MethodCode]
		if !ok {
			row, err := q.GetMethod(ctx, store.GetMethodParams{BusinessID: d.BusinessID, Code: pay.MethodCode})
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return syncapi.Verdict{}, err
			}
			mt, ok = row, err == nil
			methods[pay.MethodCode] = mt
		}
		if !ok || (mt.Kind != "cash" && mt.Kind != "manual") || (mt.Kind == "cash") != (pay.MethodCode == "cash") {
			return syncapi.Verdict{}, apperr.New(apperr.KindUnprocessable, api.RejectUnsupportedPay, "Metode bayar tidak didukung").
				WithDetail("Metode %q tidak bisa dipakai untuk pelunasan kasbon.", pay.MethodCode)
		}
		if !mt.Enabled {
			f.add(api.ReviewMethodDisabled)
		}
		if pay.MethodCode == "cash" && *pay.Tendered-*pay.ChangeDue != pay.Amount {
			f.add(api.ReviewCashInconsistent)
		}
	}

	for _, pay := range p.Payments {
		// Exactly once per payment id: the same repayment in another mutation writes nothing.
		prev, err := q.GetPaymentTarget(ctx, store.GetPaymentTargetParams{BusinessID: d.BusinessID, ID: pay.ID})
		if err == nil {
			if prev.ReceivableID.Valid && prev.ReceivableID.UUID == pay.ReceivableID && prev.Amount == pay.Amount {
				continue
			}
			return syncapi.Verdict{}, apperr.New(apperr.KindUnprocessable, api.RejectPaymentIDTaken, "ID pembayaran sudah dipakai").
				WithDetail("Pembayaran %s sudah ada.", pay.ID)
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return syncapi.Verdict{}, err
		}

		rec, err := q.LockReceivable(ctx, store.LockReceivableParams{BusinessID: d.BusinessID, ID: pay.ReceivableID})
		if errors.Is(err, pgx.ErrNoRows) {
			return syncapi.Verdict{}, apperr.New(apperr.KindUnprocessable, api.RejectUnknownReceivable, "Kasbon tidak dikenal").
				WithDetail("Kasbon %s tidak ada di usaha ini.", pay.ReceivableID)
		}
		if err != nil {
			return syncapi.Verdict{}, err
		}
		var own flags
		if p.CustomerID != nil && *p.CustomerID != rec.CustomerID {
			own.add(api.ReviewCustomerMismatch)
		}
		if rec.Status != "open" {
			own.add(api.ReviewReceivableClosed)
		} else if pay.Amount > rec.Amount-rec.PaidAmount {
			own.add(api.ReviewRepaymentOver)
		}
		pext := map[string]any{}
		for k, v := range ext {
			pext[k] = v
		}
		if len(own) > 0 {
			pext["review"] = own.sorted()
		}
		extJSON, _ := json.Marshal(pext)
		when := pay.CreatedAt
		if when.IsZero() {
			when = m.CreatedAt
		}
		n, err := q.InsertRepayment(ctx, store.InsertRepaymentParams{
			ID: pay.ID, BusinessID: d.BusinessID, OutletID: d.OutletID, DeviceID: nullUUID(d.ID), ShiftID: shift,
			ReceivableID: nullUUID(rec.ID), MethodCode: pay.MethodCode, Amount: pay.Amount,
			Tendered: pgInt8(pay.Tendered), ChangeDue: pgInt8(pay.ChangeDue), Reference: pgText(pay.Reference),
			CreatedBy: nullUUID(m.ActorID), CreatedAt: when, Ext: extJSON,
		})
		if err != nil {
			return syncapi.Verdict{}, fmt.Errorf("insert repayment %s: %w", pay.ID, err)
		}
		if n == 0 {
			// Another push of the same repayment committed while this one waited for the kasbon
			// lock: it is recorded already, so this one writes nothing.
			if prev, err := q.GetPaymentTarget(ctx, store.GetPaymentTargetParams{BusinessID: d.BusinessID, ID: pay.ID}); err == nil &&
				prev.ReceivableID.Valid && prev.ReceivableID.UUID == pay.ReceivableID && prev.Amount == pay.Amount {
				continue
			}
			return syncapi.Verdict{}, apperr.New(apperr.KindUnprocessable, api.RejectPaymentIDTaken, "ID pembayaran sudah dipakai").
				WithDetail("Pembayaran %s sudah ada.", pay.ID)
		}
		for _, c := range own {
			f.add(c)
		}
		// A closed kasbon keeps its figures: on a written-off one, growing paid_amount would make
		// paid_amount + written_off_amount exceed the kasbon. The payment row holds the money.
		after := store.AddRepaidRow{PaidAmount: rec.PaidAmount, Status: rec.Status}
		if rec.Status == "open" {
			if after, err = q.AddRepaid(ctx, store.AddRepaidParams{Amount: pay.Amount, BusinessID: d.BusinessID, ID: rec.ID}); err != nil {
				return syncapi.Verdict{}, fmt.Errorf("repay receivable %s: %w", rec.ID, err)
			}
		}
		if err := announceRepayment(ctx, tx, d.BusinessID, nullUUID(d.OutletID), nullUUID(d.ID), nullUUID(m.ActorID),
			pay.ID, rec.ID, rec.CustomerID, pay.MethodCode, pay.Amount, rec.Status, after, when); err != nil {
			return syncapi.Verdict{}, err
		}
	}
	return verdict(f), nil
}

// announceRepayment tells tablets the kasbon changed and publishes receivable.payment_received
// (docs/architecture/events.md).
func announceRepayment(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, outlet, device, actor uuid.NullUUID,
	paymentID, receivableID, customerID uuid.UUID, method string, amount int64, before string, after store.AddRepaidRow, at time.Time) error {
	if err := api.Changed(ctx, tx, businessID, api.EntityReceivable, receivableID, "upsert"); err != nil {
		return err
	}
	publish := func(typ string, payload map[string]any) error {
		ev, err := events.New(typ, businessID, payload)
		if err != nil {
			return err
		}
		ev.OutletID, ev.DeviceID, ev.ActorID = outlet, device, actor
		if !at.IsZero() && !at.After(time.Now()) {
			ev.OccurredAt = at.UTC()
		}
		return events.Publish(ctx, tx, ev)
	}
	return publish("receivable.payment_received", map[string]any{
		"payment_id": paymentID, "receivable_id": receivableID, "customer_id": customerID, "method_code": method,
		"amount": amount, "paid_amount": after.PaidAmount, "status": after.Status, "closed_now": before == "open" && after.Status != "open",
	})
}

func pgInt8(v *int64) pgtype.Int8 {
	if v == nil {
		return pgtype.Int8{}
	}
	return pgtype.Int8{Int64: *v, Valid: true}
}

func pgText(s *string) pgtype.Text {
	if s == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *s, Valid: true}
}

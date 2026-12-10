package purchasing

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/modules/purchasing/api"
	"pos/api/internal/modules/purchasing/store"
)

func isSupplierNameTaken(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505" && pg.ConstraintName == "purchase_suppliers_name"
}

func supplierOf(s store.PurchaseSupplier) api.Supplier {
	return api.Supplier{
		ID: s.ID, Name: s.Name, Contact: s.Contact.String, Phone: s.Phone.String, Address: s.Address.String,
		Note: s.Note.String, TermDays: int(s.TermDays), Archived: s.ArchivedAt != nil, UpdatedAt: s.UpdatedAt,
	}
}

func trim(v string) string { return strings.TrimSpace(v) }

// textOK trims a free text and checks its length in characters.
func textOK(v string, max int) (string, bool) {
	v = strings.TrimSpace(v)
	return v, utf8.RuneCountInString(v) <= max
}

// Suppliers implements api.Service.
func (s *Service) Suppliers(ctx context.Context, businessID uuid.UUID, includeArchived bool) ([]api.Supplier, error) {
	out := []api.Supplier{}
	err := s.read(ctx, businessID, func(tx pgx.Tx, q *store.Queries, _ map[string]bool) error {
		today, err := s.today(ctx, tx, businessID)
		if err != nil {
			return err
		}
		rows, err := q.ListSuppliers(ctx, store.ListSuppliersParams{BusinessID: businessID, IncludeArchived: includeArchived, Today: today})
		if err != nil {
			return fmt.Errorf("purchasing: list suppliers: %w", err)
		}
		for _, r := range rows {
			sup := supplierOf(store.PurchaseSupplier{
				ID: r.ID, Name: r.Name, Contact: r.Contact, Phone: r.Phone, Address: r.Address, Note: r.Note,
				TermDays: r.TermDays, ArchivedAt: r.ArchivedAt, UpdatedAt: r.UpdatedAt,
			})
			sup.Outstanding, sup.Overdue = r.Outstanding, r.Overdue
			out = append(out, sup)
		}
		return nil
	})
	return out, err
}

// CreateSupplier implements api.Service. The same id sent again returns the stored supplier.
func (s *Service) CreateSupplier(ctx context.Context, businessID uuid.UUID, in api.NewSupplier) (api.Supplier, error) {
	name, nameOK := textOK(in.Name, 80)
	contact, c1 := textOK(in.Contact, 80)
	phone, c2 := textOK(in.Phone, 30)
	address, c3 := textOK(in.Address, 200)
	note, c4 := textOK(in.Note, 200)
	if in.ID == uuid.Nil || name == "" || !nameOK || !c1 || !c2 || !c3 || !c4 || in.TermDays < 0 || in.TermDays > 365 {
		return api.Supplier{}, api.ErrInvalidSupplier
	}
	var out api.Supplier
	err := s.write(ctx, businessID, func(_ pgx.Tx, q *store.Queries, _ map[string]bool) error {
		row, err := q.InsertSupplier(ctx, store.InsertSupplierParams{
			ID: in.ID, BusinessID: businessID, Name: name, Contact: text(contact), Phone: text(phone), Address: text(address),
			Note: text(note), TermDays: int32(in.TermDays),
		})
		if errors.Is(err, pgx.ErrNoRows) { // the same id sent again
			old, gerr := q.GetSupplier(ctx, store.GetSupplierParams{BusinessID: businessID, ID: in.ID})
			if gerr != nil {
				return api.ErrSupplierIDTaken
			}
			out = supplierOf(old)
			return nil
		}
		if isSupplierNameTaken(err) {
			return api.ErrSupplierNameTaken
		}
		if err != nil {
			return fmt.Errorf("purchasing: insert supplier: %w", err)
		}
		out = supplierOf(row)
		return nil
	})
	return out, err
}

// UpdateSupplier implements api.Service. A supplier with running orders or open bills cannot be archived.
func (s *Service) UpdateSupplier(ctx context.Context, businessID, id uuid.UUID, p api.SupplierPatch) (api.Supplier, error) {
	arg := store.UpdateSupplierParams{BusinessID: businessID, ID: id}
	bad := false
	set := func(dst *pgtype.Text, v *string, max int, required bool) {
		if v == nil {
			return
		}
		t, ok := textOK(*v, max)
		if !ok || (required && t == "") {
			bad = true
		}
		*dst = pgtype.Text{String: t, Valid: true}
	}
	set(&arg.Name, p.Name, 80, true)
	set(&arg.Contact, p.Contact, 80, false)
	set(&arg.Phone, p.Phone, 30, false)
	set(&arg.Address, p.Address, 200, false)
	set(&arg.Note, p.Note, 200, false)
	if p.TermDays != nil {
		if *p.TermDays < 0 || *p.TermDays > 365 {
			bad = true
		}
		arg.TermDays = pgtype.Int4{Int32: int32(*p.TermDays), Valid: true}
	}
	if p.Archived != nil {
		arg.Archived = pgtype.Bool{Bool: *p.Archived, Valid: true}
	}
	if bad {
		return api.Supplier{}, api.ErrInvalidSupplier
	}
	var out api.Supplier
	err := s.write(ctx, businessID, func(_ pgx.Tx, q *store.Queries, _ map[string]bool) error {
		if p.Archived != nil && *p.Archived {
			owed, err := q.SupplierOutstanding(ctx, store.SupplierOutstandingParams{BusinessID: businessID, SupplierID: id})
			if err != nil {
				return fmt.Errorf("purchasing: supplier balance: %w", err)
			}
			open, err := q.SupplierOpenOrders(ctx, store.SupplierOpenOrdersParams{BusinessID: businessID, SupplierID: id})
			if err != nil {
				return fmt.Errorf("purchasing: supplier orders: %w", err)
			}
			if owed > 0 || open > 0 {
				return api.ErrSupplierHasOpen
			}
		}
		row, err := q.UpdateSupplier(ctx, arg)
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrNotFound
		}
		if isSupplierNameTaken(err) {
			return api.ErrSupplierNameTaken
		}
		if err != nil {
			return fmt.Errorf("purchasing: update supplier %s: %w", id, err)
		}
		out = supplierOf(row)
		return nil
	})
	return out, err
}

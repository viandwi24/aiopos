package pricetypes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	platform "pos/api/internal/core/platform/api"
	"pos/api/internal/modules/pricetypes/api"
	"pos/api/internal/modules/pricetypes/store"
	"pos/api/internal/platform/tenant"
)

// Service is the admin side of the module. It implements api.Service.
type Service struct {
	run     *tenant.Runner
	modules platform.Modules
}

var _ api.Service = (*Service)(nil)

// NewService returns the admin service. modules answers whether the module is on for a business.
func NewService(run *tenant.Runner, modules platform.Modules) *Service {
	return &Service{run: run, modules: modules}
}

// tx opens a transaction and refuses it when the module is off. write=false uses a read transaction.
func (s *Service) tx(ctx context.Context, businessID uuid.UUID, write bool, fn func(ctx context.Context, tx pgx.Tx, q *store.Queries) error) error {
	ctx = tenant.WithBusiness(ctx, businessID)
	body := func(ctx context.Context, tx pgx.Tx) error {
		on, err := s.modules.ActiveKeys(ctx, tx)
		if err != nil {
			return err
		}
		if !on[api.Key] {
			return api.ErrNotActive.WithDetail("Nyalakan modul Tipe pelanggan dan harga lebih dulu.")
		}
		return fn(ctx, tx, store.New(tx))
	}
	if write {
		return s.run.Tx(ctx, businessID, body)
	}
	return s.run.ReadTx(ctx, businessID, body)
}

func invalid(field, format string, args ...any) error {
	return api.ErrInvalid.WithDetail(format, args...).WithField(field, "invalid", fmt.Sprintf(format, args...))
}

func pgText(s string) pgtype.Text { return pgtype.Text{String: s, Valid: true} }

func nameKey(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

func (s *Service) audit(ctx context.Context, q *store.Queries, businessID uuid.UUID, by api.Actor, action string, target uuid.UUID, data any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return q.InsertAuditLog(ctx, store.InsertAuditLogParams{
		BusinessID: businessID, ActorMembershipID: by.MembershipID, ActorUserID: by.UserID, Action: action,
		TargetType: pgText("price_types"), TargetID: uuid.NullUUID{UUID: target, Valid: target != uuid.Nil}, Data: raw,
	})
}

func changed(ctx context.Context, q *store.Queries, businessID uuid.UUID, entity string, id uuid.UUID, op string) error {
	return q.InsertChangeLog(ctx, store.InsertChangeLogParams{BusinessID: businessID, Entity: entity, EntityID: id, Op: op})
}

func checkName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if c := utf8.RuneCountInString(name); c < 1 || c > api.MaxNameLen {
		return "", invalid("name", "Nama tipe 1 sampai %d karakter.", api.MaxNameLen)
	}
	return name, nil
}

// ListTypes implements api.Service.
func (s *Service) ListTypes(ctx context.Context, businessID uuid.UUID) ([]api.Type, error) {
	var out []api.Type
	err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		var err error
		out, err = listTypes(ctx, q, businessID)
		return err
	})
	return out, err
}

func listTypes(ctx context.Context, q *store.Queries, businessID uuid.UUID) ([]api.Type, error) {
	rows, err := q.ListTypes(ctx, businessID)
	if err != nil {
		return nil, fmt.Errorf("types: %w", err)
	}
	out := make([]api.Type, 0, len(rows))
	for _, r := range rows {
		out = append(out, api.Type{ID: r.ID, Name: r.Name, Sort: r.Sort, CustomerCount: r.CustomerCount, PriceCount: r.PriceCount})
	}
	return out, nil
}

// CreateType implements api.Service. The same id again is a resend: it returns the type that is there.
func (s *Service) CreateType(ctx context.Context, businessID, id uuid.UUID, in api.TypeInput, by api.Actor) (api.Type, error) {
	name, err := checkName(in.Name)
	if err != nil {
		return api.Type{}, err
	}
	if id == uuid.Nil {
		return api.Type{}, invalid("id", "id wajib (UUID).")
	}
	if in.Sort < 0 || in.Sort > 1000 {
		return api.Type{}, invalid("sort", "Urutan 0 sampai 1000.")
	}
	var out api.Type
	err = s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		if old, err := q.GetType(ctx, store.GetTypeParams{BusinessID: businessID, ID: id}); err == nil {
			out = api.Type{ID: old.ID, Name: old.Name, Sort: old.Sort}
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("type: %w", err)
		}
		active, err := listTypes(ctx, q, businessID)
		if err != nil {
			return err
		}
		if len(active) >= api.MaxActiveTypes {
			return invalid("name", "Paling banyak %d tipe aktif. Arsipkan yang tidak dipakai.", api.MaxActiveTypes)
		}
		for _, t := range active {
			if nameKey(t.Name) == nameKey(name) {
				return api.ErrNameTaken
			}
		}
		if err := q.InsertType(ctx, store.InsertTypeParams{ID: id, BusinessID: businessID, Name: name, Sort: in.Sort}); err != nil {
			return fmt.Errorf("insert type: %w", err)
		}
		if err := changed(ctx, q, businessID, api.EntityType, id, "upsert"); err != nil {
			return err
		}
		out = api.Type{ID: id, Name: name, Sort: in.Sort}
		return s.audit(ctx, q, businessID, by, "price_types.type_created", id, map[string]any{"name": name})
	})
	return out, err
}

// UpdateType implements api.Service.
func (s *Service) UpdateType(ctx context.Context, businessID, id uuid.UUID, in api.TypeInput, by api.Actor) (api.Type, error) {
	name, err := checkName(in.Name)
	if err != nil {
		return api.Type{}, err
	}
	if in.Sort < 0 || in.Sort > 1000 {
		return api.Type{}, invalid("sort", "Urutan 0 sampai 1000.")
	}
	var out api.Type
	err = s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		if _, err := q.GetType(ctx, store.GetTypeParams{BusinessID: businessID, ID: id}); errors.Is(err, pgx.ErrNoRows) {
			return api.ErrTypeNotFound
		} else if err != nil {
			return fmt.Errorf("type: %w", err)
		}
		if !in.Archived {
			active, err := listTypes(ctx, q, businessID)
			if err != nil {
				return err
			}
			for _, t := range active {
				if t.ID != id && nameKey(t.Name) == nameKey(name) {
					return api.ErrNameTaken
				}
			}
		}
		if _, err := q.UpdateType(ctx, store.UpdateTypeParams{BusinessID: businessID, ID: id, Name: name, Sort: in.Sort, Archived: in.Archived}); err != nil {
			return fmt.Errorf("update type: %w", err)
		}
		op := "upsert"
		if in.Archived {
			op = "archive"
		}
		if err := changed(ctx, q, businessID, api.EntityType, id, op); err != nil {
			return err
		}
		out = api.Type{ID: id, Name: name, Sort: in.Sort}
		return s.audit(ctx, q, businessID, by, "price_types.type_changed", id, map[string]any{"name": name, "archived": in.Archived})
	})
	return out, err
}

// Matrix implements api.Service.
func (s *Service) Matrix(ctx context.Context, businessID uuid.UUID, mq api.MatrixQuery) (api.Matrix, error) {
	limit := mq.Limit
	if limit < 1 || limit > api.MaxMatrixPage {
		limit = api.DefaultPage
	}
	offset := max(mq.Offset, 0)
	var out api.Matrix
	err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		types, err := listTypes(ctx, q, businessID)
		if err != nil {
			return err
		}
		out.Types = types
		items, err := matrixItems(ctx, q, businessID, strings.TrimSpace(mq.Query), limit+1, offset, types)
		if err != nil {
			return err
		}
		if len(items) > limit {
			out.HasMore = true
			items = items[:limit]
		}
		out.Items = items
		return nil
	})
	return out, err
}

func matrixItems(ctx context.Context, q *store.Queries, businessID uuid.UUID, query string, limit, offset int, types []api.Type) ([]api.MatrixItem, error) {
	rows, err := q.MatrixVariants(ctx, store.MatrixVariantsParams{BusinessID: businessID, Query: query, MaxRows: int32(limit), SkipRows: int32(offset)})
	if err != nil {
		return nil, fmt.Errorf("matrix: %w", err)
	}
	ids := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.VariantID)
	}
	prices, err := q.PricesOfVariants(ctx, store.PricesOfVariantsParams{BusinessID: businessID, VariantIds: ids})
	if err != nil {
		return nil, fmt.Errorf("matrix prices: %w", err)
	}
	active := map[uuid.UUID]bool{}
	order := map[uuid.UUID]int{}
	for i, t := range types {
		active[t.ID] = true
		order[t.ID] = i
	}
	byVariant := map[uuid.UUID][]api.TypePrice{}
	for _, p := range prices {
		if active[p.TypeID] {
			byVariant[p.VariantID] = append(byVariant[p.VariantID], api.TypePrice{TypeID: p.TypeID, Price: p.Price})
		}
	}
	out := make([]api.MatrixItem, 0, len(rows))
	for _, r := range rows {
		ps := byVariant[r.VariantID]
		for i := 1; i < len(ps); i++ { // insertion sort by the column order of the types
			for j := i; j > 0 && order[ps[j].TypeID] < order[ps[j-1].TypeID]; j-- {
				ps[j], ps[j-1] = ps[j-1], ps[j]
			}
		}
		if ps == nil {
			ps = []api.TypePrice{}
		}
		var barcode *string
		if r.Barcode.Valid {
			barcode = &r.Barcode.String
		}
		out = append(out, api.MatrixItem{
			VariantID: r.VariantID, ProductName: r.ProductName, VariantName: r.VariantName, SKU: r.Sku, Barcode: barcode,
			BasePrice: r.BasePrice, Prices: ps,
		})
	}
	return out, nil
}

// SetPrice implements api.Service.
func (s *Service) SetPrice(ctx context.Context, businessID, typeID, variantID uuid.UUID, price *int64, by api.Actor) error {
	if price != nil && (*price < 0 || *price > api.MaxPrice) {
		return invalid("price", "Harga harus rupiah bulat 0 sampai %d.", api.MaxPrice)
	}
	return s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		_, err := setPrice(ctx, q, businessID, typeID, variantID, price)
		if err != nil {
			return err
		}
		data := map[string]any{"type_id": typeID, "variant_id": variantID}
		if price != nil {
			data["price"] = *price
		}
		return s.audit(ctx, q, businessID, by, "price_types.price_set", variantID, data)
	})
}

// setPrice writes one price and tells the devices; it reports whether anything changed.
func setPrice(ctx context.Context, q *store.Queries, businessID, typeID, variantID uuid.UUID, price *int64) (bool, error) {
	t, err := q.GetType(ctx, store.GetTypeParams{BusinessID: businessID, ID: typeID})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && t.ArchivedAt != nil) {
		return false, api.ErrTypeNotFound
	}
	if err != nil {
		return false, fmt.Errorf("type: %w", err)
	}
	if _, err := q.VariantExists(ctx, store.VariantExistsParams{BusinessID: businessID, ID: variantID}); errors.Is(err, pgx.ErrNoRows) {
		return false, api.ErrVariantNotFound
	} else if err != nil {
		return false, fmt.Errorf("variant: %w", err)
	}
	old, oldErr := q.GetPrice(ctx, store.GetPriceParams{BusinessID: businessID, TypeID: typeID, VariantID: variantID})
	if oldErr != nil && !errors.Is(oldErr, pgx.ErrNoRows) {
		return false, fmt.Errorf("price: %w", oldErr)
	}
	exists := oldErr == nil && old.ArchivedAt == nil
	if price == nil {
		if !exists {
			return false, nil
		}
		id, err := q.ArchivePrice(ctx, store.ArchivePriceParams{BusinessID: businessID, TypeID: typeID, VariantID: variantID})
		if err != nil {
			return false, fmt.Errorf("archive price: %w", err)
		}
		return true, changed(ctx, q, businessID, api.EntityPrice, id, "archive")
	}
	if exists && old.Price == *price {
		return false, nil
	}
	newID, err := uuid.NewV7()
	if err != nil {
		return false, err
	}
	id, err := q.UpsertPrice(ctx, store.UpsertPriceParams{ID: newID, BusinessID: businessID, TypeID: typeID, VariantID: variantID, Price: *price})
	if err != nil {
		return false, fmt.Errorf("upsert price: %w", err)
	}
	return true, changed(ctx, q, businessID, api.EntityPrice, id, "upsert")
}

// CustomerTypes implements api.Service.
func (s *Service) CustomerTypes(ctx context.Context, businessID uuid.UUID, ids []uuid.UUID) ([]api.CustomerType, error) {
	if len(ids) > api.MaxCustomerIDs {
		return nil, invalid("ids", "Paling banyak %d pelanggan sekali tanya.", api.MaxCustomerIDs)
	}
	out := []api.CustomerType{}
	err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		rows, err := q.CustomerTypesOf(ctx, store.CustomerTypesOfParams{BusinessID: businessID, CustomerIds: ids})
		if err != nil {
			return fmt.Errorf("customer types: %w", err)
		}
		types, err := listTypes(ctx, q, businessID)
		if err != nil {
			return err
		}
		active := map[uuid.UUID]bool{}
		for _, t := range types {
			active[t.ID] = true
		}
		for _, r := range rows {
			if r.TypeID.Valid && active[r.TypeID.UUID] {
				id := r.TypeID.UUID
				out = append(out, api.CustomerType{CustomerID: r.CustomerID, TypeID: &id})
			}
		}
		return nil
	})
	return out, err
}

// SetCustomerType implements api.Service.
func (s *Service) SetCustomerType(ctx context.Context, businessID, customerID uuid.UUID, typeID *uuid.UUID, by api.Actor) (api.CustomerType, error) {
	err := s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		if _, err := q.CustomerExists(ctx, store.CustomerExistsParams{BusinessID: businessID, ID: customerID}); errors.Is(err, pgx.ErrNoRows) {
			return api.ErrCustomerMissing
		} else if err != nil {
			return fmt.Errorf("customer: %w", err)
		}
		if typeID != nil {
			t, err := q.GetType(ctx, store.GetTypeParams{BusinessID: businessID, ID: *typeID})
			if errors.Is(err, pgx.ErrNoRows) || (err == nil && t.ArchivedAt != nil) {
				return api.ErrTypeNotFound
			}
			if err != nil {
				return fmt.Errorf("type: %w", err)
			}
		}
		if err := setCustomerType(ctx, q, businessID, customerID, typeID); err != nil {
			return err
		}
		data := map[string]any{"customer_id": customerID}
		if typeID != nil {
			data["type_id"] = *typeID
		}
		return s.audit(ctx, q, businessID, by, "price_types.customer_type_set", customerID, data)
	})
	if err != nil {
		return api.CustomerType{}, err
	}
	return api.CustomerType{CustomerID: customerID, TypeID: typeID}, nil
}

func setCustomerType(ctx context.Context, q *store.Queries, businessID, customerID uuid.UUID, typeID *uuid.UUID) error {
	nu := uuid.NullUUID{}
	if typeID != nil {
		nu = uuid.NullUUID{UUID: *typeID, Valid: true}
	}
	if err := q.UpsertCustomerType(ctx, store.UpsertCustomerTypeParams{BusinessID: businessID, CustomerID: customerID, TypeID: nu}); err != nil {
		return fmt.Errorf("upsert customer type: %w", err)
	}
	return changed(ctx, q, businessID, api.EntityCustomer, customerID, "upsert")
}

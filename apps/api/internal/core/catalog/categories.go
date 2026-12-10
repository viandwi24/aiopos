package catalog

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/catalog/api"
	"pos/api/internal/core/catalog/store"
)

func toCategory(c store.Category) api.Category {
	return api.Category{ID: c.ID, Name: c.Name, Sort: c.Sort, Archived: c.ArchivedAt != nil}
}

// ListCategories returns categories ordered by sort, then name.
func (s *Service) ListCategories(ctx context.Context, includeArchived bool) ([]api.Category, error) {
	var out []api.Category
	err := s.read(ctx, func(ctx context.Context, q *store.Queries, biz uuid.UUID) error {
		rows, err := q.ListCategories(ctx, store.ListCategoriesParams{BusinessID: biz, IncludeArchived: includeArchived})
		if err != nil {
			return err
		}
		out = make([]api.Category, 0, len(rows))
		for _, r := range rows {
			out = append(out, toCategory(r))
		}
		return nil
	})
	return out, err
}

// CreateCategory adds a category with the id the client chose.
func (s *Service) CreateCategory(ctx context.Context, in api.CreateCategory) (api.Category, error) {
	name, err := text("name", in.Name, api.MaxCategoryLen, true)
	if err != nil {
		return api.Category{}, err
	}
	if in.ID == uuid.Nil {
		return api.Category{}, fieldErr("id", "required", "Wajib diisi.")
	}
	var out api.Category
	err = s.run(ctx, func(ctx context.Context, q *store.Queries, biz uuid.UUID) error {
		c, err := q.InsertCategory(ctx, store.InsertCategoryParams{ID: in.ID, BusinessID: biz, Name: name, Sort: in.Sort})
		if err != nil {
			return mapWrite(err)
		}
		out = toCategory(c)
		return change(ctx, q, biz, api.EntityCategory, c.ID, false)
	})
	return out, err
}

// UpdateCategory renames, reorders, archives or restores a category.
func (s *Service) UpdateCategory(ctx context.Context, id uuid.UUID, in api.UpdateCategory) (api.Category, error) {
	p := store.UpdateCategoryParams{ID: id}
	if in.Name.Set {
		name, err := text("name", in.Name.Value, api.MaxCategoryLen, true)
		if err != nil {
			return api.Category{}, err
		}
		p.Name = pgtype.Text{String: name, Valid: true}
	}
	if in.Sort.Set {
		p.Sort = pgtype.Int4{Int32: in.Sort.Value, Valid: true}
	}
	if in.Archived.Set {
		p.Archived = pgtype.Bool{Bool: in.Archived.Value, Valid: true}
	}
	var out api.Category
	err := s.run(ctx, func(ctx context.Context, q *store.Queries, biz uuid.UUID) error {
		p.BusinessID = biz
		if _, err := q.GetCategoryForUpdate(ctx, store.GetCategoryForUpdateParams{BusinessID: biz, ID: id}); err != nil {
			return notFound(err, "Kategori")
		}
		c, err := q.UpdateCategory(ctx, p)
		if err != nil {
			return err
		}
		out = toCategory(c)
		return change(ctx, q, biz, api.EntityCategory, c.ID, c.ArchivedAt != nil)
	})
	return out, err
}

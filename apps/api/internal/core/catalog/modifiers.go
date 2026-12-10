package catalog

import (
	"context"
	"slices"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/catalog/api"
	"pos/api/internal/core/catalog/store"
	"pos/api/internal/platform/money"
)

// Option groups (CORE-09). A group carries its options: changing an option changes the group's
// version and writes one change_log entry for the group ("modifier_group"). Products only point at
// groups (modifier_group_ids), so a price change of an option reaches every product at once.

func toOption(m store.Modifier) api.ModifierOption {
	return api.ModifierOption{
		ID: m.ID, Name: m.Name, PriceDelta: money.IDR(m.PriceDelta), Sort: m.Sort, Archived: m.ArchivedAt != nil,
	}
}

// assembleGroups attaches options to groups with one query.
func assembleGroups(ctx context.Context, q *store.Queries, biz uuid.UUID, rows []store.ModifierGroup) ([]api.ModifierGroup, error) {
	out := make([]api.ModifierGroup, 0, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	ids := make([]uuid.UUID, len(rows))
	for i, g := range rows {
		ids[i] = g.ID
	}
	mods, err := q.ListModifiersOfGroups(ctx, store.ListModifiersOfGroupsParams{BusinessID: biz, GroupIds: ids})
	if err != nil {
		return nil, err
	}
	byGroup := map[uuid.UUID][]api.ModifierOption{}
	for _, m := range mods {
		byGroup[m.GroupID] = append(byGroup[m.GroupID], toOption(m))
	}
	for _, g := range rows {
		opts := byGroup[g.ID]
		if opts == nil {
			opts = []api.ModifierOption{}
		}
		out = append(out, api.ModifierGroup{
			ID: g.ID, Name: g.Name, MinSelect: int(g.MinSelect), MaxSelect: int(g.MaxSelect), Sort: g.Sort,
			Archived: g.ArchivedAt != nil, Options: opts, UpdatedAt: g.UpdatedAt,
		})
	}
	return out, nil
}

func loadGroup(ctx context.Context, q *store.Queries, biz, id uuid.UUID) (api.ModifierGroup, error) {
	g, err := q.GetModifierGroup(ctx, store.GetModifierGroupParams{BusinessID: biz, ID: id})
	if err != nil {
		return api.ModifierGroup{}, notFound(err, "Grup opsi")
	}
	gs, err := assembleGroups(ctx, q, biz, []store.ModifierGroup{g})
	if err != nil {
		return api.ModifierGroup{}, err
	}
	return gs[0], nil
}

// groupChange reads the group back and records it for the devices.
func groupChange(ctx context.Context, q *store.Queries, biz, id uuid.UUID) (api.ModifierGroup, error) {
	g, err := loadGroup(ctx, q, biz, id)
	if err != nil {
		return g, err
	}
	return g, change(ctx, q, biz, api.EntityModifierGroup, id, g.Archived)
}

func activeOptions(g api.ModifierGroup) int {
	n := 0
	for _, o := range g.Options {
		if !o.Archived {
			n++
		}
	}
	return n
}

// selectBounds checks min and max against each other and the limits.
func selectBounds(minSel, maxSel int) error {
	if minSel < 0 || minSel > api.MaxModifierSelect {
		return fieldErr("min_select", "out_of_range", "Antara 0 dan 50.")
	}
	if maxSel < 1 || maxSel > api.MaxModifierSelect {
		return fieldErr("max_select", "out_of_range", "Antara 1 dan 50.")
	}
	if minSel > maxSel {
		return fieldErr("min_select", "above_max", "Minimum tidak boleh melebihi maksimum.")
	}
	return nil
}

func optionInput(field string, in api.CreateModifierOption) (string, error) {
	if in.ID == uuid.Nil {
		return "", fieldErr(field+"id", "required", "Wajib diisi.")
	}
	name, err := text(field+"name", in.Name, api.MaxModifierNameLen, true)
	if err != nil {
		return "", err
	}
	return name, price(field+"price_delta", in.PriceDelta)
}

// ListModifierGroups returns groups ordered by sort, then name, with their options.
func (s *Service) ListModifierGroups(ctx context.Context, includeArchived bool) ([]api.ModifierGroup, error) {
	var out []api.ModifierGroup
	err := s.read(ctx, func(ctx context.Context, q *store.Queries, biz uuid.UUID) error {
		rows, err := q.ListModifierGroups(ctx, store.ListModifierGroupsParams{BusinessID: biz, IncludeArchived: includeArchived})
		if err != nil {
			return err
		}
		out, err = assembleGroups(ctx, q, biz, rows)
		return err
	})
	return out, err
}

// GetModifierGroup returns one group with its options, archived ones included.
func (s *Service) GetModifierGroup(ctx context.Context, id uuid.UUID) (api.ModifierGroup, error) {
	var out api.ModifierGroup
	err := s.read(ctx, func(ctx context.Context, q *store.Queries, biz uuid.UUID) (err error) {
		out, err = loadGroup(ctx, q, biz, id)
		return err
	})
	return out, err
}

// CreateModifierGroup adds a group with its options in one transaction.
func (s *Service) CreateModifierGroup(ctx context.Context, in api.CreateModifierGroup) (api.ModifierGroup, error) {
	if in.ID == uuid.Nil {
		return api.ModifierGroup{}, fieldErr("id", "required", "Wajib diisi.")
	}
	name, err := text("name", in.Name, api.MaxModifierNameLen, true)
	if err != nil {
		return api.ModifierGroup{}, err
	}
	maxSel := in.MaxSelect
	if maxSel == 0 {
		maxSel = 1
	}
	if err := selectBounds(in.MinSelect, maxSel); err != nil {
		return api.ModifierGroup{}, err
	}
	if len(in.Options) > api.MaxModifierOptions {
		return api.ModifierGroup{}, api.ErrTooManyModifiers.WithDetail("Paling banyak %d opsi per grup.", api.MaxModifierOptions)
	}
	if in.MinSelect > len(in.Options) {
		return api.ModifierGroup{}, api.ErrModifierMinExceedsOptions
	}
	names := make([]string, len(in.Options))
	seen := map[uuid.UUID]bool{}
	for i, o := range in.Options {
		field := "options[" + strconv.Itoa(i) + "]."
		if names[i], err = optionInput(field, o); err != nil {
			return api.ModifierGroup{}, err
		}
		if seen[o.ID] || o.ID == in.ID {
			return api.ModifierGroup{}, fieldErr(field+"id", "duplicate", "ID dipakai dua kali.")
		}
		seen[o.ID] = true
	}
	var out api.ModifierGroup
	err = s.run(ctx, func(ctx context.Context, q *store.Queries, biz uuid.UUID) error {
		if _, err := q.InsertModifierGroup(ctx, store.InsertModifierGroupParams{
			ID: in.ID, BusinessID: biz, Name: name, MinSelect: int16(in.MinSelect), MaxSelect: int16(maxSel), Sort: in.Sort,
		}); err != nil {
			return mapWrite(err)
		}
		for i, o := range in.Options {
			if _, err := q.InsertModifier(ctx, store.InsertModifierParams{
				ID: o.ID, BusinessID: biz, GroupID: in.ID, Name: names[i], PriceDelta: o.PriceDelta.Int64(), Sort: int32(i),
			}); err != nil {
				return mapWrite(err)
			}
		}
		out, err = groupChange(ctx, q, biz, in.ID)
		return err
	})
	return out, err
}

// UpdateModifierGroup renames, changes bounds or order, archives or restores a group. Archiving or
// restoring also changes every product that uses the group: an archived group is left out of
// their modifier_group_ids.
func (s *Service) UpdateModifierGroup(ctx context.Context, id uuid.UUID, in api.UpdateModifierGroup) (api.ModifierGroup, error) {
	p := store.UpdateModifierGroupParams{ID: id}
	if in.Name.Set {
		name, err := text("name", in.Name.Value, api.MaxModifierNameLen, true)
		if err != nil {
			return api.ModifierGroup{}, err
		}
		p.Name = pgtype.Text{String: name, Valid: true}
	}
	if in.Sort.Set {
		p.Sort = pgtype.Int4{Int32: in.Sort.Value, Valid: true}
	}
	if in.Archived.Set {
		p.Archived = pgtype.Bool{Bool: in.Archived.Value, Valid: true}
	}
	var out api.ModifierGroup
	err := s.run(ctx, func(ctx context.Context, q *store.Queries, biz uuid.UUID) error {
		p.BusinessID = biz
		cur, err := q.GetModifierGroupForUpdate(ctx, store.GetModifierGroupForUpdateParams{BusinessID: biz, ID: id})
		if err != nil {
			return notFound(err, "Grup opsi")
		}
		minSel, maxSel := int(cur.MinSelect), int(cur.MaxSelect)
		if in.MinSelect.Set {
			minSel = in.MinSelect.Value
		}
		if in.MaxSelect.Set {
			maxSel = in.MaxSelect.Value
		}
		if in.MinSelect.Set || in.MaxSelect.Set {
			if err := selectBounds(minSel, maxSel); err != nil {
				return err
			}
			n, err := q.CountActiveModifiers(ctx, store.CountActiveModifiersParams{BusinessID: biz, GroupID: id})
			if err != nil {
				return err
			}
			if int64(minSel) > n {
				return api.ErrModifierMinExceedsOptions
			}
			p.MinSelect = pgtype.Int2{Int16: int16(minSel), Valid: true}
			p.MaxSelect = pgtype.Int2{Int16: int16(maxSel), Valid: true}
		}
		g, err := q.UpdateModifierGroup(ctx, p)
		if err != nil {
			return err
		}
		if (cur.ArchivedAt != nil) != (g.ArchivedAt != nil) {
			if err := s.touchProductsOfGroup(ctx, q, biz, id); err != nil {
				return err
			}
		}
		out, err = groupChange(ctx, q, biz, id)
		return err
	})
	return out, err
}

func (s *Service) touchProductsOfGroup(ctx context.Context, q *store.Queries, biz, group uuid.UUID) error {
	ids, err := q.ListProductsOfGroup(ctx, store.ListProductsOfGroupParams{BusinessID: biz, GroupID: group})
	if err != nil {
		return err
	}
	for _, pid := range ids {
		if _, err := q.TouchProduct(ctx, store.TouchProductParams{BusinessID: biz, ID: pid}); err != nil {
			return err
		}
		if _, err := s.productChange(ctx, q, biz, pid); err != nil {
			return err
		}
	}
	return nil
}

// AddModifierOption adds an option at the end of a group.
func (s *Service) AddModifierOption(ctx context.Context, groupID uuid.UUID, in api.CreateModifierOption) (api.ModifierGroup, error) {
	name, err := optionInput("", in)
	if err != nil {
		return api.ModifierGroup{}, err
	}
	var out api.ModifierGroup
	err = s.run(ctx, func(ctx context.Context, q *store.Queries, biz uuid.UUID) error {
		if _, err := q.GetModifierGroupForUpdate(ctx, store.GetModifierGroupForUpdateParams{BusinessID: biz, ID: groupID}); err != nil {
			return notFound(err, "Grup opsi")
		}
		sort, err := q.NextModifierSort(ctx, store.NextModifierSortParams{BusinessID: biz, GroupID: groupID})
		if err != nil {
			return err
		}
		if int(sort) >= api.MaxModifierOptions {
			// sort counts every option ever added (archived ones included), so this is an upper
			// bound on the options of the group.
			g, err := loadGroup(ctx, q, biz, groupID)
			if err != nil {
				return err
			}
			if len(g.Options) >= api.MaxModifierOptions {
				return api.ErrTooManyModifiers.WithDetail("Paling banyak %d opsi per grup.", api.MaxModifierOptions)
			}
		}
		if _, err := q.InsertModifier(ctx, store.InsertModifierParams{
			ID: in.ID, BusinessID: biz, GroupID: groupID, Name: name, PriceDelta: in.PriceDelta.Int64(), Sort: sort,
		}); err != nil {
			return mapWrite(err)
		}
		if err := q.TouchModifierGroup(ctx, store.TouchModifierGroupParams{BusinessID: biz, ID: groupID}); err != nil {
			return err
		}
		out, err = groupChange(ctx, q, biz, groupID)
		return err
	})
	return out, err
}

// UpdateModifierOption changes an option, or archives and restores it. Archiving is refused when
// the group would be left with fewer active options than its minimum.
func (s *Service) UpdateModifierOption(ctx context.Context, groupID, optionID uuid.UUID, in api.UpdateModifierOption) (api.ModifierGroup, error) {
	p := store.UpdateModifierParams{GroupID: groupID, ID: optionID}
	if in.Name.Set {
		name, err := text("name", in.Name.Value, api.MaxModifierNameLen, true)
		if err != nil {
			return api.ModifierGroup{}, err
		}
		p.Name = pgtype.Text{String: name, Valid: true}
	}
	if in.PriceDelta.Set {
		if err := price("price_delta", in.PriceDelta.Value); err != nil {
			return api.ModifierGroup{}, err
		}
		p.PriceDelta = pgtype.Int8{Int64: in.PriceDelta.Value.Int64(), Valid: true}
	}
	if in.Sort.Set {
		p.Sort = pgtype.Int4{Int32: in.Sort.Value, Valid: true}
	}
	if in.Archived.Set {
		p.Archived = pgtype.Bool{Bool: in.Archived.Value, Valid: true}
	}
	var out api.ModifierGroup
	err := s.run(ctx, func(ctx context.Context, q *store.Queries, biz uuid.UUID) error {
		p.BusinessID = biz
		g, err := q.GetModifierGroupForUpdate(ctx, store.GetModifierGroupForUpdateParams{BusinessID: biz, ID: groupID})
		if err != nil {
			return notFound(err, "Grup opsi")
		}
		cur, err := q.GetModifierForUpdate(ctx, store.GetModifierForUpdateParams{BusinessID: biz, GroupID: groupID, ID: optionID})
		if err != nil {
			return notFound(err, "Opsi")
		}
		if in.Archived.Set && in.Archived.Value && cur.ArchivedAt == nil {
			n, err := q.CountActiveModifiers(ctx, store.CountActiveModifiersParams{BusinessID: biz, GroupID: groupID})
			if err != nil {
				return err
			}
			if n-1 < int64(g.MinSelect) {
				return api.ErrModifierMinExceedsOptions
			}
		}
		if _, err := q.UpdateModifier(ctx, p); err != nil {
			return err
		}
		if err := q.TouchModifierGroup(ctx, store.TouchModifierGroupParams{BusinessID: biz, ID: groupID}); err != nil {
			return err
		}
		out, err = groupChange(ctx, q, biz, groupID)
		return err
	})
	return out, err
}

// SetProductModifierGroups replaces the groups of a product. Every group must exist and be active.
func (s *Service) SetProductModifierGroups(ctx context.Context, productID uuid.UUID, ifMatch string, groupIDs []uuid.UUID) (api.Product, error) {
	if len(groupIDs) > api.MaxGroupsPerProduct {
		return api.Product{}, fieldErr("group_ids", "too_many", "Paling banyak 20 grup per produk.")
	}
	for i, id := range groupIDs {
		if slices.Contains(groupIDs[:i], id) {
			return api.Product{}, fieldErr("group_ids", "duplicate", "Grup dipasang dua kali.")
		}
	}
	var out api.Product
	err := s.run(ctx, func(ctx context.Context, q *store.Queries, biz uuid.UUID) error {
		prod, err := q.GetProductForUpdate(ctx, store.GetProductForUpdateParams{BusinessID: biz, ID: productID})
		if err != nil {
			return notFound(err, "Produk")
		}
		if err := checkIfMatch(ifMatch, prod); err != nil {
			return err
		}
		groups, err := q.ListModifierGroupsByIDs(ctx, store.ListModifierGroupsByIDsParams{BusinessID: biz, Ids: groupIDs})
		if err != nil {
			return err
		}
		live := map[uuid.UUID]bool{}
		for _, g := range groups {
			live[g.ID] = g.ArchivedAt == nil
		}
		for _, id := range groupIDs {
			active, ok := live[id]
			if !ok {
				return fieldErr("group_ids", "not_found", "Grup opsi tidak ditemukan.")
			}
			if !active {
				return fieldErr("group_ids", "archived", "Grup opsi sudah diarsipkan.")
			}
		}
		if err := q.DeleteProductModifierGroups(ctx, store.DeleteProductModifierGroupsParams{BusinessID: biz, ProductID: productID}); err != nil {
			return err
		}
		for i, id := range groupIDs {
			if err := q.InsertProductModifierGroup(ctx, store.InsertProductModifierGroupParams{
				BusinessID: biz, ProductID: productID, GroupID: id, Sort: int32(i),
			}); err != nil {
				return err
			}
		}
		if _, err := q.TouchProduct(ctx, store.TouchProductParams{BusinessID: biz, ID: productID}); err != nil {
			return err
		}
		out, err = s.productChange(ctx, q, biz, productID)
		return err
	})
	return out, err
}

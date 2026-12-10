-- Catalog queries (docs/specs/catalog.md). Always called inside tenant.Tx: RLS limits every row to
-- the business, and business_id is still passed so the composite foreign keys and the unique
-- (business_id, sku) rule hold.

-- name: InsertCategory :one
insert into categories (id, business_id, name, sort)
values (@id, @business_id, @name, @sort)
returning *;

-- name: GetCategory :one
select * from categories where business_id = @business_id and id = @id;

-- name: GetCategoryForUpdate :one
select * from categories where business_id = @business_id and id = @id for update;

-- name: UpdateCategory :one
update categories set
    name = coalesce(sqlc.narg('name'), name),
    sort = coalesce(sqlc.narg('sort')::integer, sort),
    archived_at = case
        when sqlc.narg('archived')::boolean is null then archived_at
        when sqlc.narg('archived')::boolean then coalesce(archived_at, now())
        else null end,
    updated_at = now()
where business_id = @business_id and id = @id
returning *;

-- name: ListCategories :many
select * from categories
where business_id = @business_id and (@include_archived::boolean or archived_at is null)
order by sort, lower(name), id;

-- Sync readers (core/sync serves these to devices): live (not archived) rows only, since an
-- archived entity goes to the device as an archive without data. Snapshot pages go by id.
-- name: ListCategoriesByIDs :many
select * from categories
where business_id = @business_id and id = any(@ids::uuid[]) and archived_at is null;

-- name: SnapshotCategories :many
select * from categories
where business_id = @business_id and id > @after and archived_at is null
order by id
limit @row_limit;

-- name: ListProductsByIDs :many
select * from products
where business_id = @business_id and id = any(@ids::uuid[]) and archived_at is null;

-- name: SnapshotProducts :many
select * from products
where business_id = @business_id and id > @after and archived_at is null
order by id
limit @row_limit;

-- name: InsertProduct :one
insert into products (id, business_id, category_id, name, kind, track_stock, tax_exempt, fee_flag)
values (@id, @business_id, @category_id, @name, @kind, @track_stock, @tax_exempt, @fee_flag)
returning *;

-- name: GetProduct :one
select * from products where business_id = @business_id and id = @id;

-- name: GetProductForUpdate :one
select * from products where business_id = @business_id and id = @id for update;

-- name: UpdateProduct :one
update products set
    name = coalesce(sqlc.narg('name'), name),
    category_id = case when @set_category::boolean then sqlc.narg('category_id')::uuid else category_id end,
    image_file_id = case when @set_image::boolean then sqlc.narg('image_file_id')::uuid else image_file_id end,
    kind = coalesce(sqlc.narg('kind'), kind),
    track_stock = coalesce(sqlc.narg('track_stock')::boolean, track_stock),
    tax_exempt = coalesce(sqlc.narg('tax_exempt')::boolean, tax_exempt),
    fee_flag = coalesce(sqlc.narg('fee_flag')::boolean, fee_flag),
    archived_at = case
        when sqlc.narg('archived')::boolean is null then archived_at
        when sqlc.narg('archived')::boolean then coalesce(archived_at, now())
        else null end,
    updated_at = now()
where business_id = @business_id and id = @id
returning *;

-- A change to a variant is a change to its product: the product carries the ETag and the sync entry.
-- name: TouchProduct :one
update products set updated_at = now()
where business_id = @business_id and id = @id
returning *;

-- Keyset page ordered by (lower(name), id); name_key is the value the next cursor carries. q matches name, SKU and barcode; sku is an exact SKU
-- lookup over active and archived variants (the "SKU already used" warning).
-- name: ListProducts :many
select sqlc.embed(p), lower(p.name)::text as name_key from products p
where p.business_id = @business_id
  and (@include_archived::boolean or sqlc.narg('sku')::text is not null or p.archived_at is null)
  and (sqlc.narg('category_id')::uuid is null or p.category_id = sqlc.narg('category_id')::uuid)
  and (sqlc.narg('sku')::text is null or exists (
        select 1 from product_variants v
        where v.business_id = p.business_id and v.product_id = p.id and v.sku = sqlc.narg('sku')::text))
  and (sqlc.narg('q')::text is null or p.name ilike '%' || sqlc.narg('q')::text || '%' escape '\' or exists (
        select 1 from product_variants v
        where v.business_id = p.business_id and v.product_id = p.id
          and (v.sku ilike '%' || sqlc.narg('q')::text || '%' escape '\'
               or v.barcode ilike '%' || sqlc.narg('q')::text || '%' escape '\')))
  and (sqlc.narg('after_name')::text is null
       or (lower(p.name), p.id) > (sqlc.narg('after_name')::text, sqlc.narg('after_id')::uuid))
order by lower(p.name), p.id
limit @row_limit;

-- name: InsertVariant :one
insert into product_variants (id, business_id, product_id, name, is_default, sku, barcode, price, cost, sort)
values (@id, @business_id, @product_id, @name, @is_default, @sku, @barcode, @price, @cost, @sort)
returning *;

-- name: GetVariantForUpdate :one
select * from product_variants
where business_id = @business_id and product_id = @product_id and id = @id for update;

-- name: UpdateVariant :one
update product_variants set
    name = coalesce(sqlc.narg('name'), name),
    price = coalesce(sqlc.narg('price')::bigint, price),
    cost = case when @set_cost::boolean then sqlc.narg('cost')::bigint else cost end,
    sku = coalesce(sqlc.narg('sku'), sku),
    barcode = case when @set_barcode::boolean then sqlc.narg('barcode')::text else barcode end,
    archived_at = case
        when sqlc.narg('archived')::boolean is null then archived_at
        when sqlc.narg('archived')::boolean then coalesce(archived_at, now())
        else null end,
    updated_at = now()
where business_id = @business_id and product_id = @product_id and id = @id
returning *;

-- name: ListVariantsOfProducts :many
select * from product_variants
where business_id = @business_id and product_id = any(@product_ids::uuid[])
order by product_id, is_default desc, sort, id;

-- name: CountActiveVariants :one
select count(*) from product_variants
where business_id = @business_id and product_id = @product_id and archived_at is null;

-- name: ProductIsActiveBundle :one
-- retail.bundles: the product is a live bundle, so the module takes its components and the core must not take its own stock.
select exists (select 1 from bundles_products where business_id = @business_id and product_id = @product_id and archived_at is null)::boolean as is_bundle;

-- name: NextVariantSort :one
select (coalesce(max(sort), 0) + 1)::integer from product_variants
where business_id = @business_id and product_id = @product_id;

-- Links to archived groups are left out: an archived group is not offered at the till and the
-- admin shows it again once restored.
-- name: ListModifierGroupLinks :many
select l.product_id, l.group_id from product_modifier_groups l
join modifier_groups g on g.business_id = l.business_id and g.id = l.group_id
where l.business_id = @business_id and l.product_id = any(@product_ids::uuid[]) and g.archived_at is null
order by l.product_id, l.sort, l.group_id;

-- Devices learn about catalog changes through the change log (docs/architecture/offline-sync.md).
-- Entities: category and product (a product carries its variants). Write this late in the
-- transaction: the row insert takes a per-business lock until commit.
-- name: InsertChange :exec
insert into change_log (business_id, entity, entity_id, op)
values (@business_id, @entity, @entity_id, @op);

-- True when another variant of the business already uses the SKU (archived ones count: the unique
-- constraint does). exclude_id is the variant being edited, or the zero UUID.
-- name: SkuInUse :one
select exists (
    select 1 from product_variants
    where business_id = @business_id and sku = @sku and id <> @exclude_id
);

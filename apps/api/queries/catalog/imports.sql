-- Product import (CORE-10, docs/specs/catalog.md). Always inside tenant.Tx.

-- name: InsertProductImport :exec
insert into product_imports (id, business_id, file_name, file_sha256, mode, total_rows,
    created_count, updated_count, skipped_count, error_count, outlet_id, created_by)
values (@id, @business_id, @file_name, @file_sha256, @mode, @total_rows,
    @created_count, @updated_count, @skipped_count, @error_count, @outlet_id, @created_by);

-- Every variant whose SKU appears in the file, archived ones too (the SKU stays taken).
-- name: VariantsBySKU :many
select v.id, v.product_id, v.sku, v.price, v.cost, v.barcode, v.archived_at, p.archived_at as product_archived_at
from product_variants v
join products p on p.business_id = v.business_id and p.id = v.product_id
where v.business_id = @business_id and v.sku = any(@skus::text[]);

-- name: ActiveOutletIDs :many
select id from outlets where business_id = @business_id and archived_at is null order by created_at, id;

-- name: OutletIsActive :one
select exists (select 1 from outlets where business_id = @business_id and id = @id and archived_at is null);

-- Opening stock of an imported variant (reason 'initial'). The stock domain owns movements once
-- it exists; until then the import writes the ledger row and its balance in the same transaction
-- (ADR-0008: the balance is the sum of the movements).
-- name: InsertInitialStock :exec
insert into stock_movements (id, business_id, outlet_id, variant_id, qty_delta, reason, ref_type, ref_id, note, created_by, created_at)
values (@id, @business_id, @outlet_id, @variant_id, @qty::numeric, 'initial', 'product_import', @import_id, 'Stok awal dari impor produk', @created_by, now());

-- name: AddStockBalance :exec
insert into stock_balances (business_id, outlet_id, variant_id, on_hand)
values (@business_id, @outlet_id, @variant_id, @qty::numeric)
on conflict (business_id, outlet_id, variant_id)
do update set on_hand = stock_balances.on_hand + excluded.on_hand, updated_at = now();

-- PAR-05: export, edit-by-import and bulk actions. Always inside tenant.Tx.

-- One row per variant for the Excel export, archived ones only on request.
-- name: ExportVariants :many
select v.id as variant_id, v.product_id, v.name as variant_name, v.is_default, v.sku, v.barcode, v.price, v.cost,
       coalesce(v.min_stock::text, '')::text as min_stock, v.archived_at as variant_archived_at,
       p.name as product_name, p.track_stock, p.archived_at as product_archived_at,
       coalesce(c.name, '')::text as category_name
from product_variants v
join products p on p.business_id = v.business_id and p.id = v.product_id
left join categories c on c.business_id = p.business_id and c.id = p.category_id
where v.business_id = @business_id
  and (@include_archived::boolean or (p.archived_at is null and v.archived_at is null))
order by lower(p.name), p.id, v.is_default desc, v.sort, v.id;

-- Variants an edit-import row may point at: by variant id or SKU, archived ones too.
-- name: ImportTargets :many
select v.id, v.product_id, v.name, v.is_default, v.sku, v.barcode, v.price, v.cost, coalesce(v.min_stock::text, '')::text as min_stock,
       v.archived_at as variant_archived_at,
       p.name as product_name, p.category_id, p.track_stock, p.archived_at as product_archived_at
from product_variants v
join products p on p.business_id = v.business_id and p.id = v.product_id
where v.business_id = @business_id and (v.id = any(@ids::uuid[]) or v.sku = any(@skus::text[]));

-- name: SetVariantMinStock :exec
update product_variants set min_stock = (sqlc.narg('min_stock')::text)::numeric
where business_id = @business_id and id = @id;

-- name: ProductsForUpdate :many
select * from products where business_id = @business_id and id = any(@ids::uuid[]) order by id for update;

-- Bulk writes. Every one is a single statement over the given ids, in the caller's transaction.
-- name: BulkSetProductsArchived :exec
update products set archived_at = case when @archived::boolean then coalesce(archived_at, now()) else null end, updated_at = now()
where business_id = @business_id and id = any(@ids::uuid[]);

-- name: BulkSetProductsCategory :exec
update products set category_id = sqlc.narg('category_id')::uuid, updated_at = now()
where business_id = @business_id and id = any(@ids::uuid[]);

-- name: BulkSetVariantPrices :exec
update product_variants v set price = (@prices::bigint[])[x.n], updated_at = now()
from generate_series(1, cardinality(@variant_ids::uuid[])) as x(n)
where v.business_id = @business_id and v.id = (@variant_ids::uuid[])[x.n];

-- name: BulkSetMinStock :exec
update product_variants set min_stock = (sqlc.narg('min_stock')::text)::numeric
where business_id = @business_id and product_id = any(@product_ids::uuid[]) and archived_at is null;

-- name: BulkTouchProducts :exec
update products set updated_at = now() where business_id = @business_id and id = any(@ids::uuid[]);

-- name: BulkInsertChanges :exec
insert into change_log (business_id, entity, entity_id, op)
select @business_id, 'product', (@ids::uuid[])[x.n], (@ops::text[])[x.n]
from generate_series(1, cardinality(@ids::uuid[])) as x(n);

-- name: BulkInsertPriceAudits :exec
insert into audit_log (business_id, actor_membership_id, actor_user_id, action, target_type, target_id, data)
select @business_id, sqlc.narg('actor_membership_id'), sqlc.narg('actor_user_id'), 'product.price_changed', 'product_variant',
       (@variant_ids::uuid[])[x.n], (@data::jsonb[])[x.n]
from generate_series(1, cardinality(@variant_ids::uuid[])) as x(n);

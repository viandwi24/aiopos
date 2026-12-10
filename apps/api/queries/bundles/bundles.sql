-- Module retail.bundles (PAR-17). Every query runs inside a tenant transaction (row level security decides the
-- business; business_id is still passed so keys and plans stay tight). Quantities are whole numbers of the
-- component's base unit per bundle.

-- name: ProductForBundle :one
-- A live product of the catalog: the module only configures what exists and is not archived.
select p.id, p.name, p.track_stock,
       coalesce((select v.price from product_variants v
                 where v.business_id = p.business_id and v.product_id = p.id and v.archived_at is null
                 order by v.is_default desc, v.sort, v.id limit 1), 0)::bigint as price
from products p
where p.business_id = @business_id and p.id = @id and p.archived_at is null;

-- name: ComponentVariants :many
-- The variants a bundle may be made of, with their cost and whether their stock is tracked.
select v.id, v.product_id, p.name as product_name, v.name as variant_name, v.sku, v.cost, p.track_stock,
       exists (select 1 from fnb_recipes r where r.business_id = v.business_id and r.variant_id = v.id)::boolean as has_recipe
from product_variants v
join products p on p.business_id = v.business_id and p.id = v.product_id
where v.business_id = @business_id and v.id = any(@ids::uuid[]) and v.archived_at is null and p.archived_at is null;

-- name: IsBundleProduct :one
select exists (select 1 from bundles_products where business_id = @business_id and product_id = @product_id and archived_at is null)::boolean as is_bundle;

-- name: ProductIsComponent :one
-- True when a variant of the product is a component of a live bundle (a bundle may not hold a bundle).
select exists (select 1 from bundles_items i
               join bundles_products b on b.business_id = i.business_id and b.product_id = i.product_id and b.archived_at is null
               join product_variants v on v.business_id = i.business_id and v.id = i.component_variant_id
               where i.business_id = @business_id and v.product_id = @product_id)::boolean as is_component;

-- name: LockBundles :exec
-- Serializes the saves of bundles of a business (the nesting check reads other bundles' rows): a transaction-scoped
-- advisory lock for the rows that do not exist yet, and a row lock on the ones that do.
select pg_advisory_xact_lock(hashtextextended('retail.bundles:' || (@business_id::uuid)::text, 0));

-- name: LockedBundleRows :many
select product_id from bundles_products where business_id = @business_id order by product_id for update;

-- name: GetBundle :one
select product_id, archived_at from bundles_products where business_id = @business_id and product_id = @product_id;

-- name: UpsertBundle :exec
insert into bundles_products (business_id, product_id) values (@business_id, @product_id)
on conflict (business_id, product_id) do update set archived_at = null, updated_at = now();

-- name: ArchiveBundle :execrows
update bundles_products set archived_at = coalesce(archived_at, now()), updated_at = now()
where business_id = @business_id and product_id = @product_id;

-- name: DeleteItemsOfBundle :exec
delete from bundles_items where business_id = @business_id and product_id = @product_id;

-- name: InsertItem :exec
insert into bundles_items (business_id, product_id, component_variant_id, qty, sort)
values (@business_id, @product_id, @component_variant_id, @qty, @sort);

-- name: ListBundles :many
select b.product_id, p.name as product_name, p.track_stock,
       coalesce((select v.price from product_variants v
                 where v.business_id = p.business_id and v.product_id = p.id and v.archived_at is null
                 order by v.is_default desc, v.sort, v.id limit 1), 0)::bigint as price
from bundles_products b
join products p on p.business_id = b.business_id and p.id = b.product_id
where b.business_id = @business_id and b.archived_at is null
order by p.name, b.product_id;

-- name: ItemsOfBundles :many
-- The components of bundles with what the admin needs to read them: the variant, its cost, and the on-hand sum over
-- the outlets when its stock is tracked (empty when it is not).
select i.product_id, i.component_variant_id, i.qty, i.sort,
       p.name as product_name, v.name as variant_name, v.sku, v.cost, p.track_stock,
       (case when p.track_stock then coalesce((select sum(s.on_hand) from stock_balances s
                                               where s.business_id = i.business_id and s.variant_id = i.component_variant_id), 0)::text
             else '' end)::text as on_hand
from bundles_items i
join product_variants v on v.business_id = i.business_id and v.id = i.component_variant_id
join products p on p.business_id = v.business_id and p.id = v.product_id
where i.business_id = @business_id and i.product_id = any(@ids::uuid[])
order by i.product_id, i.sort, i.component_variant_id;

-- name: DeviceBundles :many
select product_id from bundles_products
where business_id = @business_id and archived_at is null and product_id > @after
order by product_id limit @max_rows;

-- name: DeviceBundlesByID :many
select product_id, archived_at from bundles_products where business_id = @business_id and product_id = any(@ids::uuid[]);

-- name: DeviceItems :many
select product_id, component_variant_id, qty from bundles_items
where business_id = @business_id and product_id = any(@ids::uuid[])
order by product_id, sort, component_variant_id;

-- name: InsertChangeLog :exec
insert into change_log (business_id, outlet_id, entity, entity_id, op)
values (@business_id, null, @entity, @entity_id, @op);

-- name: InsertAuditLog :exec
insert into audit_log (business_id, actor_membership_id, actor_user_id, action, target_type, target_id, data)
values (@business_id, @actor_membership_id, @actor_user_id, @action, @target_type, @target_id, @data);

-- name: OrderForBundles :one
select id, outlet_id, status, created_at from orders where business_id = @business_id and id = @id;

-- name: SaleLinesOfBundles :many
-- The active lines of a paid order whose product is (or was) a bundle, with the quantity sold in thousandths.
-- Which contents apply is the version valid at the order's created_at (VersionAt); a removed bundle still counts for
-- a sale made before the removal.
select l.id, l.variant_id, v.product_id, (l.qty * 1000)::bigint as qty_milli
from order_lines l
join product_variants v on v.business_id = l.business_id and v.id = l.variant_id
where l.business_id = @business_id and l.order_id = @order_id and l.status = 'active'
  and exists (select 1 from bundles_products bp where bp.business_id = l.business_id and bp.product_id = v.product_id)
order by l.created_at, l.id;

-- name: NextVersion :one
-- The number of the next version of a bundle and when it starts: now, but never before (or at) the previous one, so
-- valid_from always rises with the version.
select (coalesce(max(version), 0) + 1)::int as next_version,
       greatest(clock_timestamp(), coalesce(max(valid_from), '-infinity'::timestamptz) + interval '1 microsecond')::timestamptz as valid_from
from bundles_versions where business_id = @business_id and product_id = @product_id;

-- name: InsertVersion :exec
insert into bundles_versions (id, business_id, product_id, version, removed, valid_from, created_by)
values (@id, @business_id, @product_id, @version, @removed, @valid_from, @created_by);

-- name: InsertVersionItem :exec
insert into bundles_version_items (business_id, version_id, component_variant_id, qty, sort)
values (@business_id, @version_id, @component_variant_id, @qty, @sort);

-- name: VersionAt :one
-- The version valid at a moment: the latest one that started at or before it.
select id, removed from bundles_versions
where business_id = @business_id and product_id = @product_id and valid_from <= @at
order by valid_from desc, version desc limit 1;

-- name: FirstVersion :one
-- A sale dated before the first version (a till clock that runs behind, or a product that became a bundle after the
-- sale): the first version, the only contents the bundle ever had at that point.
select id, removed from bundles_versions
where business_id = @business_id and product_id = @product_id
order by version limit 1;

-- name: ItemsOfVersionWithCost :many
-- The contents of a version with each component's cost now: what a sale snapshots.
select i.component_variant_id, i.qty, v.cost
from bundles_version_items i
join product_variants v on v.business_id = i.business_id and v.id = i.component_variant_id
where i.business_id = @business_id and i.version_id = @version_id
order by i.sort, i.component_variant_id;

-- name: SnapshotOfLine :many
select id, order_line_id, component_variant_id, qty_per, unit_cost
from bundles_order_lines
where business_id = @business_id and order_line_id = any(@line_ids::uuid[])
order by order_line_id, component_variant_id;

-- name: CurrentItemsWithCost :many
-- Only for a bundle that has no version (rows written straight into bundles_items, e.g. demo data, never saved through
-- the service): its contents now. A saved bundle always has a version and never gets here.
select i.component_variant_id, i.qty, v.cost
from bundles_items i
join product_variants v on v.business_id = i.business_id and v.id = i.component_variant_id
where i.business_id = @business_id and i.product_id = @product_id
order by i.sort, i.component_variant_id;

-- name: InsertOrderLine :execrows
insert into bundles_order_lines (id, business_id, order_id, order_line_id, component_variant_id, qty_per, unit_cost, created_at)
values (@id, @business_id, @order_id, @order_line_id, @component_variant_id, @qty_per, @unit_cost, @created_at)
on conflict (business_id, order_line_id, component_variant_id) do nothing;

-- name: RefundForBundles :one
-- The outlet the stock goes back to is the one the sale took it from (the order's), not the refund device's.
select r.id, o.outlet_id, r.order_id, r.restock
from refunds r
join orders o on o.business_id = r.business_id and o.id = r.order_id
where r.business_id = @business_id and r.id = @id;

-- name: RefundLinesOfBundles :many
-- Refunded lines whose order line was a bundle: its components, per unit of the bundle, with the refunded quantity.
select rl.id, rl.order_line_id, b.component_variant_id, b.qty_per, (rl.qty * 1000)::bigint as qty_milli
from refund_lines rl
join bundles_order_lines b on b.business_id = rl.business_id and b.order_line_id = rl.order_line_id
where rl.business_id = @business_id and rl.refund_id = @refund_id
order by rl.id, b.component_variant_id;

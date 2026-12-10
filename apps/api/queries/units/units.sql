-- Module retail.units (PAR-06). Every query runs inside a tenant transaction (row level security decides the
-- business; business_id is still passed so keys and plans stay tight). Quantities and factors are thousandths
-- (numeric(12,3) * 1000, integer) so no float ever touches them.

-- name: VariantForUnits :one
-- A live variant of the catalog: the module only configures what exists and is not archived.
select v.id, v.product_id, p.name as product_name, v.name as variant_name, v.sku, v.price
from product_variants v
join products p on p.business_id = v.business_id and p.id = v.product_id
where v.business_id = @business_id and v.id = @id and v.archived_at is null and p.archived_at is null;

-- name: ListUnitVariants :many
select u.variant_id, v.product_id, p.name as product_name, v.name as variant_name, v.sku, v.price, u.base_unit,
       (select count(*) from units_variant_units x where x.business_id = u.business_id and x.variant_id = u.variant_id and x.archived_at is null)::int as units_count,
       (select count(*) from units_price_tiers t where t.business_id = u.business_id and t.variant_id = u.variant_id)::int as tiers_count
from units_variants u
join product_variants v on v.business_id = u.business_id and v.id = u.variant_id
join products p on p.business_id = v.business_id and p.id = v.product_id
where u.business_id = @business_id and u.archived_at is null
order by p.name, v.name, u.variant_id;

-- name: GetUnitVariant :one
select variant_id, base_unit, archived_at from units_variants where business_id = @business_id and variant_id = @variant_id;

-- name: UpsertUnitVariant :exec
insert into units_variants (business_id, variant_id, base_unit) values (@business_id, @variant_id, @base_unit)
on conflict (business_id, variant_id) do update set base_unit = excluded.base_unit, archived_at = null, updated_at = now();

-- name: ArchiveUnitVariant :execrows
update units_variants set archived_at = coalesce(archived_at, now()), updated_at = now()
where business_id = @business_id and variant_id = @variant_id;

-- name: UnitsOfVariants :many
select id, variant_id, name, (factor * 1000)::bigint as factor_milli, price, barcode, sort, archived_at
from units_variant_units
where business_id = @business_id and variant_id = any(@ids::uuid[]) and archived_at is null
order by variant_id, sort, created_at, id;

-- name: TiersOfVariants :many
select id, variant_id, unit_id, (min_qty * 1000)::bigint as min_qty_milli, price
from units_price_tiers
where business_id = @business_id and variant_id = any(@ids::uuid[])
order by variant_id, min_qty;

-- name: UpsertUnit :execrows
-- The id comes from the client. A row of another business with the same id is never touched (the where clause),
-- and the caller reads zero rows as a conflict.
insert into units_variant_units (id, business_id, variant_id, name, factor, price, barcode, sort)
values (@id, @business_id, @variant_id, @name, (@factor_milli::bigint)::numeric / 1000, @price, @barcode, @sort)
on conflict (id) do update set name = excluded.name, factor = excluded.factor, price = excluded.price,
    barcode = excluded.barcode, sort = excluded.sort, archived_at = null, updated_at = now()
where units_variant_units.business_id = excluded.business_id and units_variant_units.variant_id = excluded.variant_id;

-- name: ArchiveUnitsExcept :exec
update units_variant_units set archived_at = coalesce(archived_at, now()), updated_at = now()
where business_id = @business_id and variant_id = @variant_id and archived_at is null and not (id = any(@keep::uuid[]));

-- name: DeleteTiersOfVariant :exec
delete from units_price_tiers where business_id = @business_id and variant_id = @variant_id;

-- name: InsertTier :exec
insert into units_price_tiers (id, business_id, variant_id, unit_id, min_qty, price)
values (@id, @business_id, @variant_id, @unit_id, (@min_qty_milli::bigint)::numeric / 1000, @price);

-- name: DeviceVariants :many
select variant_id, base_unit from units_variants
where business_id = @business_id and archived_at is null and variant_id > @after
order by variant_id limit @max_rows;

-- name: DeviceVariantsByID :many
select variant_id, base_unit, archived_at from units_variants
where business_id = @business_id and variant_id = any(@ids::uuid[]);

-- name: InsertChangeLog :exec
insert into change_log (business_id, outlet_id, entity, entity_id, op)
values (@business_id, null, @entity, @entity_id, @op);

-- name: InsertAuditLog :exec
insert into audit_log (business_id, actor_membership_id, actor_user_id, action, target_type, target_id, data)
values (@business_id, @actor_membership_id, @actor_user_id, @action, @target_type, @target_id, @data);

-- name: BarcodeTaken :one
-- True when a live unit of another variant, or a catalog variant, already carries the barcode.
select (exists (select 1 from units_variant_units x where x.business_id = @business_id and x.barcode = @barcode
                  and x.archived_at is null and x.variant_id <> @variant_id)
        or exists (select 1 from product_variants pv where pv.business_id = @business_id and pv.barcode = @barcode
                  and pv.archived_at is null))::boolean as taken;

-- name: GetActor :one
select role, status, permissions_add, permissions_remove from memberships
where business_id = @business_id and id = @id;

-- name: OrderForUnits :one
select id, outlet_id, status, closed_at, created_at from orders where business_id = @business_id and id = @id;

-- name: OrderLineForUnits :one
select id, order_id, variant_id, (qty * 1000)::bigint as qty_milli, unit_price, status
from order_lines where business_id = @business_id and id = @id;

-- name: GetUnit :one
select id, variant_id, name, (factor * 1000)::bigint as factor_milli, price, archived_at
from units_variant_units where business_id = @business_id and id = @id;

-- name: VariantPrice :one
select price from product_variants where business_id = @business_id and id = @id;

-- name: InsertOrderLineUnit :execrows
insert into units_order_lines (id, business_id, order_id, order_line_id, variant_id, unit_id, unit_name, unit_factor,
    expected_price, price_matches, created_by, created_at)
values (@id, @business_id, @order_id, @order_line_id, @variant_id, @unit_id, @unit_name, (@unit_factor_milli::bigint)::numeric / 1000,
    @expected_price, @price_matches, @created_by, @created_at)
on conflict (business_id, order_line_id) do nothing;

-- name: GetOrderLineUnit :one
select unit_id, unit_name, (unit_factor * 1000)::bigint as factor_milli from units_order_lines
where business_id = @business_id and order_line_id = @order_line_id;

-- name: UnitLinesOfOrder :many
-- The active lines of a paid order that carry a unit, with their quantity and the variant's tracking.
select u.order_line_id, u.variant_id, (u.unit_factor * 1000)::bigint as factor_milli, (l.qty * 1000)::bigint as qty_milli
from units_order_lines u
join order_lines l on l.business_id = u.business_id and l.id = u.order_line_id
join product_variants v on v.business_id = l.business_id and v.id = l.variant_id
join products p on p.business_id = v.business_id and p.id = v.product_id
where u.business_id = @business_id and u.order_id = @order_id and l.status = 'active' and p.track_stock
order by l.created_at, l.id;

-- name: RefundForUnits :one
select id, outlet_id, order_id, restock from refunds where business_id = @business_id and id = @id;

-- name: RefundLinesWithUnits :many
-- Refunded lines whose order line carried a unit and had taken stock (the core's sale movement exists).
select rl.id, rl.order_line_id, u.variant_id, (u.unit_factor * 1000)::bigint as factor_milli, (rl.qty * 1000)::bigint as qty_milli
from refund_lines rl
join units_order_lines u on u.business_id = rl.business_id and u.order_line_id = rl.order_line_id
join stock_movements s on s.business_id = rl.business_id and s.reason = 'sale' and s.ref_line_id = rl.order_line_id
where rl.business_id = @business_id and rl.refund_id = @refund_id
order by rl.id;

-- name: OutletPricesOfUnits :many
-- The price of extra units at one outlet or at all of them (outlet_id null).
select p.unit_id, p.outlet_id, p.price
from units_outlet_prices p
where p.business_id = @business_id and p.unit_id = any(@unit_ids::uuid[])
  and (sqlc.narg('outlet_id')::uuid is null or p.outlet_id = sqlc.narg('outlet_id')::uuid)
order by p.unit_id, p.outlet_id;

-- name: DeleteOutletPricesOfUnit :exec
delete from units_outlet_prices where business_id = @business_id and unit_id = @unit_id;

-- name: UpsertUnitOutletPrice :exec
insert into units_outlet_prices (business_id, outlet_id, unit_id, price, updated_by)
values (@business_id, @outlet_id, @unit_id, @price, @updated_by)
on conflict (business_id, outlet_id, unit_id) do update set price = excluded.price, updated_by = excluded.updated_by, updated_at = now();

-- name: ActiveOutletIDs :many
select id from outlets where business_id = @business_id and archived_at is null;

-- name: ExportUnitVariants :many
select variant_id, base_unit from units_variants where business_id = @business_id and archived_at is null;

-- name: ExportUnits :many
select id, variant_id, name, (factor * 1000)::bigint as factor_milli, price
from units_variant_units
where business_id = @business_id and archived_at is null
order by variant_id, sort, created_at, id;

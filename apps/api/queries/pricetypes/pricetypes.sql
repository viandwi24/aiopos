-- Module retail.price_types. Every query runs inside a tenant transaction (row level security decides the
-- business; business_id is still passed so keys and plans stay tight).

-- name: ListTypes :many
select t.id, t.name, t.sort, t.created_at, t.updated_at,
       (select count(*) from pricetypes_customer_types c where c.business_id = t.business_id and c.type_id = t.id)::bigint as customer_count,
       (select count(*) from pricetypes_variant_prices p where p.business_id = t.business_id and p.type_id = t.id and p.archived_at is null)::bigint as price_count
from pricetypes_types t
where t.business_id = @business_id and t.archived_at is null
order by t.sort, lower(t.name), t.id;

-- name: GetType :one
select id, name, sort, archived_at, created_at, updated_at from pricetypes_types
where business_id = @business_id and id = @id;

-- name: TypesByNames :many
-- Active types by lower-case name, for the Excel imports.
select id, name from pricetypes_types
where business_id = @business_id and archived_at is null and lower(btrim(name)) = any(@names::text[]);

-- name: InsertType :exec
insert into pricetypes_types (id, business_id, name, sort) values (@id, @business_id, @name, @sort);

-- name: UpdateType :execrows
update pricetypes_types set name = @name, sort = @sort,
    archived_at = case when @archived::boolean then coalesce(archived_at, now()) else null end, updated_at = now()
where business_id = @business_id and id = @id;

-- name: MatrixVariants :many
-- Sellable variants for the price matrix, by product and variant name; the query matches name, sku or barcode.
select v.id as variant_id, p.name as product_name, v.name as variant_name, v.sku, v.barcode, v.price as base_price
from product_variants v
join products p on p.business_id = v.business_id and p.id = v.product_id
where v.business_id = @business_id and v.archived_at is null and p.archived_at is null
  and (@query::text = '' or p.name ilike '%' || @query || '%' or v.name ilike '%' || @query || '%'
       or v.sku ilike '%' || @query || '%' or v.barcode ilike '%' || @query || '%')
order by lower(p.name), lower(v.name), v.id
limit @max_rows offset @skip_rows;

-- name: PricesOfVariants :many
select type_id, variant_id, price from pricetypes_variant_prices
where business_id = @business_id and archived_at is null and variant_id = any(@variant_ids::uuid[]);

-- name: VariantExists :one
select v.id from product_variants v
where v.business_id = @business_id and v.id = @id and v.archived_at is null;

-- name: VariantsByCodes :many
-- Variants by sku or barcode, for the price import.
select id, sku, barcode from product_variants
where business_id = @business_id and archived_at is null and (sku = any(@codes::text[]) or barcode = any(@codes::text[]));

-- name: UpsertPrice :one
insert into pricetypes_variant_prices (id, business_id, type_id, variant_id, price)
values (@id, @business_id, @type_id, @variant_id, @price)
on conflict (business_id, type_id, variant_id) do update set price = excluded.price, archived_at = null, updated_at = now()
returning id;

-- name: ArchivePrice :one
update pricetypes_variant_prices set archived_at = now(), updated_at = now()
where business_id = @business_id and type_id = @type_id and variant_id = @variant_id and archived_at is null
returning id;

-- name: GetPrice :one
select id, price, archived_at from pricetypes_variant_prices
where business_id = @business_id and type_id = @type_id and variant_id = @variant_id;

-- name: CustomerExists :one
select id from customers where business_id = @business_id and id = @id and archived_at is null;

-- name: CustomerTypesOf :many
select customer_id, type_id from pricetypes_customer_types
where business_id = @business_id and customer_id = any(@customer_ids::uuid[]);

-- name: UpsertCustomerType :exec
insert into pricetypes_customer_types (business_id, customer_id, type_id) values (@business_id, @customer_id, @type_id)
on conflict (business_id, customer_id) do update set type_id = excluded.type_id, updated_at = now();

-- name: CustomersByPhones :many
-- Customers for the type import: by phone (as the customers domain stores it) or by exact lower-case name.
select id, name, phone from customers
where business_id = @business_id and archived_at is null
  and ((phone is not null and phone = any(@phones::text[])) or lower(btrim(name)) = any(@names::text[]));

-- name: InsertChangeLog :exec
insert into change_log (business_id, outlet_id, entity, entity_id, op)
values (@business_id, null, @entity, @entity_id, @op);

-- name: InsertAuditLog :exec
insert into audit_log (business_id, actor_membership_id, actor_user_id, action, target_type, target_id, data)
values (@business_id, @actor_membership_id, @actor_user_id, @action, @target_type, @target_id, @data);

-- name: DeviceTypesByID :many
select id, name, sort, archived_at from pricetypes_types
where business_id = @business_id and id = any(@ids::uuid[]);

-- name: DeviceTypes :many
select id, name, sort from pricetypes_types
where business_id = @business_id and archived_at is null and id > @after
order by id limit @max_rows;

-- name: DevicePricesByID :many
select id, type_id, variant_id, price, archived_at from pricetypes_variant_prices
where business_id = @business_id and id = any(@ids::uuid[]);

-- name: DevicePrices :many
select id, type_id, variant_id, price from pricetypes_variant_prices
where business_id = @business_id and archived_at is null and id > @after
order by id limit @max_rows;

-- name: DeviceCustomerTypesByID :many
select customer_id, type_id from pricetypes_customer_types
where business_id = @business_id and customer_id = any(@ids::uuid[]);

-- name: DeviceCustomerTypes :many
select customer_id, type_id from pricetypes_customer_types
where business_id = @business_id and type_id is not null and customer_id > @after
order by customer_id limit @max_rows;

-- name: OrderForTag :one
-- The sale a tag belongs to: it exists on the server only once order.complete was applied.
select customer_id from orders where business_id = @business_id and id = @id;

-- name: OrderLinesForTag :many
-- base_unit is false for a line sold in another unit: the module retail.units writes that fact to units_order_lines
-- (never into order_lines.ext), and a type price is for the base unit only (v1).
select l.id, l.variant_id, l.unit_price, l.status, l.ext, (u.unit_factor is null or u.unit_factor = 1)::boolean as base_unit
from order_lines l
left join units_order_lines u on u.business_id = l.business_id and u.order_line_id = l.id
where l.business_id = @business_id and l.order_id = @order_id;

-- name: TypePricesFor :many
select variant_id, price from pricetypes_variant_prices
where business_id = @business_id and type_id = @type_id and archived_at is null and variant_id = any(@variant_ids::uuid[]);

-- name: GetOrderTag :one
select id, type_id, status from pricetypes_order_tags where business_id = @business_id and order_id = @order_id;

-- name: InsertOrderTag :exec
insert into pricetypes_order_tags (id, business_id, order_id, type_id, type_name, status, mismatches, created_by)
values (@id, @business_id, @order_id, @type_id, @type_name, @status, @mismatches, @created_by)
on conflict (business_id, order_id) do nothing;

-- name: OrderTagByOrder :one
select id, type_id, type_name, status, mismatches from pricetypes_order_tags
where business_id = @business_id and order_id = @order_id;

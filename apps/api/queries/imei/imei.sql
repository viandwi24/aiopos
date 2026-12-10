-- Module retail.imei (PAR-20). Every query runs inside a tenant transaction (row level security decides the
-- business; business_id is still passed so keys and plans stay tight). A serial is stored trimmed and upper-cased.

-- name: VariantForImei :one
-- A live variant of the catalog: the module only flags what exists and is not archived.
select v.id, v.product_id, p.name as product_name, v.name as variant_name, v.sku
from product_variants v
join products p on p.business_id = v.business_id and p.id = v.product_id
where v.business_id = @business_id and v.id = @id and v.archived_at is null and p.archived_at is null;

-- name: ListImeiVariants :many
select i.variant_id, v.product_id, p.name as product_name, v.name as variant_name, v.sku, i.kind,
       (select count(*) from imei_units x where x.business_id = i.business_id and x.variant_id = i.variant_id and x.status = 'in_stock')::int as in_stock,
       (select count(*) from imei_units x where x.business_id = i.business_id and x.variant_id = i.variant_id and x.status = 'returned')::int as returned,
       (select count(*) from imei_units x where x.business_id = i.business_id and x.variant_id = i.variant_id and x.status = 'sold')::int as sold
from imei_variants i
join product_variants v on v.business_id = i.business_id and v.id = i.variant_id
join products p on p.business_id = v.business_id and p.id = v.product_id
where i.business_id = @business_id and i.archived_at is null
order by p.name, v.name, i.variant_id;

-- name: GetImeiVariant :one
select variant_id, kind, archived_at from imei_variants where business_id = @business_id and variant_id = @variant_id;

-- name: UpsertImeiVariant :exec
insert into imei_variants (business_id, variant_id, kind) values (@business_id, @variant_id, @kind)
on conflict (business_id, variant_id) do update set kind = excluded.kind, archived_at = null, updated_at = now();

-- name: ArchiveImeiVariant :execrows
update imei_variants set archived_at = coalesce(archived_at, now()), updated_at = now()
where business_id = @business_id and variant_id = @variant_id and archived_at is null;

-- name: CountSellableOfVariant :one
select count(*)::int from imei_units
where business_id = @business_id and variant_id = @variant_id and status in ('in_stock', 'returned');

-- name: GetUnit :one
select id, variant_id, serial, status, outlet_id, reference, sold_order_id, sold_order_line_id, sold_at, created_at, updated_at
from imei_units where business_id = @business_id and id = @id;

-- name: GetUnitBySerial :one
select id, variant_id, serial, status, outlet_id from imei_units where business_id = @business_id and serial = @serial;

-- name: LockUnitBySerial :one
-- The sale of a serial locks its row, so two sales of the same number cannot both pass the status check.
select id, variant_id, serial, status, outlet_id from imei_units
where business_id = @business_id and serial = @serial for update;

-- name: ListUnits :many
-- Newest first (ids are UUIDv7). before = the last id of the previous page.
select u.id, u.variant_id, u.serial, u.status, u.outlet_id, u.reference, u.sold_order_id, u.sold_at, u.created_at,
       p.name as product_name, v.name as variant_name
from imei_units u
join product_variants v on v.business_id = u.business_id and v.id = u.variant_id
join products p on p.business_id = v.business_id and p.id = v.product_id
where u.business_id = @business_id
  and (@variant_id::uuid = '00000000-0000-0000-0000-000000000000'::uuid or u.variant_id = @variant_id)
  and (@status::text = '' or u.status = @status)
  and (@q::text = '' or u.serial like '%' || @q || '%')
  and (@before::uuid = '00000000-0000-0000-0000-000000000000'::uuid or u.id < @before)
order by u.id desc
limit @max_rows;

-- name: InsertUnit :execrows
-- A clash on the id (a resend) or on the serial (already known) inserts nothing; the caller looks which.
insert into imei_units (id, business_id, variant_id, serial, status, outlet_id, reference, created_by)
values (@id, @business_id, @variant_id, @serial, 'in_stock', @outlet_id, @reference, @created_by)
on conflict do nothing;

-- name: MarkUnitSold :execrows
-- Only a sellable unit moves to sold; zero rows = it was not available.
update imei_units set status = 'sold', sold_order_id = @order_id, sold_order_line_id = @order_line_id, sold_at = @sold_at, updated_at = now()
where business_id = @business_id and id = @id and status in ('in_stock', 'returned');

-- name: MarkUnitFree :execrows
-- sold -> returned (a refund or a correction) and returned -> in_stock (the owner puts it back on the shelf).
update imei_units set status = @to_status, sold_order_id = null, sold_order_line_id = null, sold_at = null, updated_at = now()
where business_id = @business_id and id = @id and status = @from_status;

-- name: InsertEvent :exec
insert into imei_events (id, business_id, unit_id, event, order_id, order_line_id, refund_id, outlet_id, note, actor_id, device_id, created_at)
values (@id, @business_id, @unit_id, @event, @order_id, @order_line_id, @refund_id, @outlet_id, @note, @actor_id, @device_id, @created_at);

-- name: EventsOfUnit :many
select id, unit_id, event, order_id, order_line_id, refund_id, outlet_id, from_outlet_id, transfer_id, note, actor_id, device_id, created_at
from imei_events where business_id = @business_id and unit_id = @unit_id
-- By id (UUIDv7, made when the row was written): a sale made offline earlier still follows the receiving.
order by id;

-- name: InsertOrderSerial :execrows
insert into imei_order_lines (id, business_id, order_id, order_line_id, variant_id, serial, unit_id, ok, problem, created_by, created_at)
values (@id, @business_id, @order_id, @order_line_id, @variant_id, @serial, @unit_id, @ok, @problem, @created_by, @created_at)
on conflict (business_id, order_line_id, serial) do nothing;

-- name: OrderForImei :one
select id, outlet_id, status, closed_at from orders where business_id = @business_id and id = @id;

-- name: OrderLineForImei :one
select id, order_id, variant_id, (qty * 1000)::bigint as qty_milli, status
from order_lines where business_id = @business_id and id = @id;

-- name: SerializedLinesOfOrder :many
-- Active lines of the order whose variant is serialized, with how many serials were recorded for each.
select l.id, l.variant_id, (l.qty * 1000)::bigint as qty_milli,
       (select count(*) from imei_order_lines s where s.business_id = l.business_id and s.order_line_id = l.id)::int as named
from order_lines l
join imei_variants i on i.business_id = l.business_id and i.variant_id = l.variant_id and i.archived_at is null
where l.business_id = @business_id and l.order_id = @order_id and l.status = 'active'
order by l.id;

-- name: RefundForImei :one
select id, outlet_id, order_id, restock from refunds where business_id = @business_id and id = @id;

-- name: RefundLinesForImei :many
select id, order_line_id, (qty * 1000)::bigint as qty_milli from refund_lines
where business_id = @business_id and refund_id = @refund_id order by id;

-- name: SoldUnitsOfLine :many
-- Units still sold on an order line, last recorded first (a partial refund frees from the end).
select u.id, u.serial, u.outlet_id from imei_units u
where u.business_id = @business_id and u.sold_order_line_id = @order_line_id and u.status = 'sold'
-- The order the sale event was written (UUIDv7 ids rise within a process); sold_at is the same for a whole line.
order by (select max(e.id::text) from imei_events e where e.business_id = u.business_id and e.unit_id = u.id and e.event = 'sold') desc;

-- name: DeviceVariants :many
select variant_id, kind from imei_variants
where business_id = @business_id and archived_at is null and variant_id > @after
order by variant_id limit @max_rows;

-- name: DeviceVariantsByID :many
select variant_id, kind from imei_variants
where business_id = @business_id and archived_at is null and variant_id = any(@ids::uuid[]);

-- name: DeviceUnits :many
-- What a till may sell: sellable units of this outlet whose variant is still serialized.
select u.id, u.variant_id, u.serial from imei_units u
join imei_variants i on i.business_id = u.business_id and i.variant_id = u.variant_id and i.archived_at is null
where u.business_id = @business_id and u.outlet_id = @outlet_id and u.status in ('in_stock', 'returned') and u.id > @after
order by u.id limit @max_rows;

-- name: DeviceUnitsByID :many
select u.id, u.variant_id, u.serial from imei_units u
join imei_variants i on i.business_id = u.business_id and i.variant_id = u.variant_id and i.archived_at is null
where u.business_id = @business_id and u.outlet_id = @outlet_id and u.status in ('in_stock', 'returned') and u.id = any(@ids::uuid[]);

-- name: InsertChangeLog :exec
insert into change_log (business_id, outlet_id, entity, entity_id, op)
values (@business_id, @outlet_id, @entity, @entity_id, @op);

-- name: InsertAuditLog :exec
insert into audit_log (business_id, actor_membership_id, actor_user_id, action, target_type, target_id, data)
values (@business_id, @actor_membership_id, @actor_user_id, @action, @target_type, @target_id, @data);

-- name: OutletExists :one
select exists (select 1 from outlets where business_id = @business_id and id = @id and archived_at is null)::boolean;

-- name: VariantForImeiAny :one
-- Names of a variant even when it is archived later: a unit keeps its history.
select p.name as product_name, v.name as variant_name
from product_variants v
join products p on p.business_id = v.business_id and p.id = v.product_id
where v.business_id = @business_id and v.id = @id;

-- name: OrderSerialRecorded :one
select exists (select 1 from imei_order_lines where business_id = @business_id and order_line_id = @order_line_id and serial = @serial)::boolean;

-- name: RefundAlreadyFreed :one
select exists (select 1 from imei_events where business_id = @business_id and refund_id = @refund_id)::boolean;

-- name: CountUnitsOfVariant :one
-- Every unit of a variant in any status: a serialized variant that has units keeps its kind.
select count(*)::int from imei_units where business_id = @business_id and variant_id = @variant_id;

-- name: CountNamedSerials :one
-- Serials already named for an order line (a refused number counts: the till did name it).
select count(*)::int from imei_order_lines where business_id = @business_id and order_line_id = @order_line_id;

-- name: RefundSlotsOfLine :many
-- Per refund of an order line: whole units refunded and how many of them are already freed (event returned). A unit
-- that is sold after its refund was handled (the serials arrive late) takes the first refund with an open slot.
select rl.refund_id, floor(rl.qty)::int as units,
       (select count(*) from imei_events e where e.business_id = rl.business_id and e.refund_id = rl.refund_id
          and e.order_line_id = rl.order_line_id and e.event = 'returned')::int as freed
from refund_lines rl
where rl.business_id = @business_id and rl.order_line_id = @order_line_id
order by rl.id;

-- name: StockGap :many
-- Core stock against serialized units per variant and outlet. Every pair that has a core balance or a unit shows.
-- The core balance is read-only here (the module never writes core tables); on_hand is a decimal of three places.
with units as (
    select variant_id, outlet_id,
           count(*) filter (where status = 'in_stock')::int as in_stock,
           count(*) filter (where status = 'returned')::int as returned
    from imei_units where business_id = @business_id group by variant_id, outlet_id
), pairs as (
    select variant_id, outlet_id from units
    union
    select b.variant_id, b.outlet_id from stock_balances b
    join imei_variants i on i.business_id = b.business_id and i.variant_id = b.variant_id and i.archived_at is null
    where b.business_id = @business_id
)
select p.variant_id, pr.name as product_name, v.name as variant_name, v.sku, o.id as outlet_id, o.name as outlet_name,
       pr.track_stock, coalesce(b.on_hand, 0)::text as core_qty, coalesce(u.in_stock, 0)::int as in_stock,
       coalesce(u.returned, 0)::int as returned,
       (coalesce(b.on_hand, 0) - coalesce(u.in_stock, 0))::text as gap
from pairs p
join imei_variants i on i.business_id = @business_id and i.variant_id = p.variant_id and i.archived_at is null
join product_variants v on v.business_id = @business_id and v.id = p.variant_id
join products pr on pr.business_id = v.business_id and pr.id = v.product_id
join outlets o on o.business_id = @business_id and o.id = p.outlet_id
left join units u on u.variant_id = p.variant_id and u.outlet_id = p.outlet_id
left join stock_balances b on b.business_id = @business_id and b.variant_id = p.variant_id and b.outlet_id = p.outlet_id
order by pr.name, v.name, p.variant_id, o.name, o.id;

-- name: VariantsBySKU :many
-- Live variants by SKU (any case), with whether they are serialized and of which kind.
select v.id as variant_id, upper(v.sku)::text as sku, coalesce(i.kind, '')::text as kind
from product_variants v
join products p on p.business_id = v.business_id and p.id = v.product_id and p.archived_at is null
left join imei_variants i on i.business_id = v.business_id and i.variant_id = v.id and i.archived_at is null
where v.business_id = @business_id and v.archived_at is null and upper(v.sku) = any(@skus::text[]);

-- name: SerialsTaken :many
select serial from imei_units where business_id = @business_id and serial = any(@serials::text[]);

-- name: LockUnitsByID :many
-- The units of a transfer, locked in a fixed order so two transfers cannot wait on each other.
select u.id, u.variant_id, u.serial, u.status, u.outlet_id, pr.track_stock,
       exists (select 1 from imei_variants i where i.business_id = u.business_id and i.variant_id = u.variant_id and i.archived_at is null)::boolean as serialized
from imei_units u
join product_variants v on v.business_id = u.business_id and v.id = u.variant_id
join products pr on pr.business_id = v.business_id and pr.id = v.product_id
where u.business_id = @business_id and u.id = any(@ids::uuid[])
order by u.id for update of u;

-- name: TransferredUnits :many
-- Units already moved by a transfer id (a resend of the same request).
select unit_id from imei_events
where business_id = @business_id and event = 'transferred' and transfer_id = @transfer_id::uuid and unit_id = any(@ids::uuid[]);

-- name: MoveUnit :execrows
update imei_units set outlet_id = @to_outlet_id, updated_at = now()
where business_id = @business_id and id = @id and outlet_id = @from_outlet_id and status in ('in_stock', 'returned');

-- name: InsertTransferEvent :exec
insert into imei_events (id, business_id, unit_id, event, outlet_id, from_outlet_id, transfer_id, note, actor_id, created_at)
values (@id, @business_id, @unit_id, 'transferred', @outlet_id, @from_outlet_id, @transfer_id, @note, @actor_id, @created_at);

-- name: TransferEventsByID :many
-- What a transfer id moved: each unit with the outlet it left and the one it reached.
select unit_id, from_outlet_id, outlet_id from imei_events
where business_id = @business_id and event = 'transferred' and transfer_id = @transfer_id::uuid
order by unit_id;

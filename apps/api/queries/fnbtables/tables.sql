-- Module fnb.tables (MOD-01). Every query runs inside a tenant transaction (row level security decides
-- the business; business_id is still passed so the primary key and the plan stay tight).

-- name: ListAreas :many
select id, outlet_id, name, sort, created_at
from fnb_areas
where business_id = @business_id and archived_at is null
  and (sqlc.narg('outlet_id')::uuid is null or outlet_id = sqlc.narg('outlet_id')::uuid)
order by sort, lower(name), id;

-- name: GetArea :one
select id, outlet_id, name, sort, archived_at from fnb_areas
where business_id = @business_id and id = @id;

-- name: InsertArea :execrows
insert into fnb_areas (id, business_id, outlet_id, name, sort)
values (@id, @business_id, @outlet_id, @name, @sort)
on conflict (id) do nothing;

-- name: UpdateArea :execrows
update fnb_areas
set name = coalesce(sqlc.narg('name')::text, name), sort = coalesce(sqlc.narg('sort')::int, sort)
where business_id = @business_id and id = @id and archived_at is null;

-- name: ArchiveArea :execrows
update fnb_areas set archived_at = now()
where business_id = @business_id and id = @id and archived_at is null;

-- name: DetachAreaTables :many
-- Tables of an archived area stay, without an area.
update fnb_tables set area_id = null
where business_id = @business_id and area_id = @area_id
returning id, outlet_id;

-- name: ListTables :many
-- Tables with the open bills on them. A link counts only while its order is still open, so a missed
-- order.paid event never leaves a table occupied.
select t.id, t.outlet_id, t.area_id, a.name as area_name, t.name, t.seats, t.sort, t.archived_at,
       coalesce((
         select jsonb_agg(jsonb_build_object('order_id', b.order_id, 'role', b.role) order by b.role desc, b.assigned_at, b.order_id)
         from fnb_table_bills b join orders o on o.business_id = b.business_id and o.id = b.order_id
         where b.business_id = t.business_id and b.table_id = t.id and b.released_at is null and o.status = 'open'
       ), '[]'::jsonb)::jsonb as bills
from fnb_tables t
left join fnb_areas a on a.business_id = t.business_id and a.id = t.area_id
where t.business_id = @business_id
  and (sqlc.narg('outlet_id')::uuid is null or t.outlet_id = sqlc.narg('outlet_id')::uuid)
  and (sqlc.arg('include_archived')::bool or t.archived_at is null)
order by t.sort, lower(t.name), t.id;

-- name: ReadTables :many
-- The tables of a device's outlet by id, archived ones included (they arrive as archive).
select t.id, t.outlet_id, t.area_id, a.name as area_name, t.name, t.seats, t.sort, t.archived_at,
       coalesce((
         select jsonb_agg(jsonb_build_object('order_id', b.order_id, 'role', b.role) order by b.role desc, b.assigned_at, b.order_id)
         from fnb_table_bills b join orders o on o.business_id = b.business_id and o.id = b.order_id
         where b.business_id = t.business_id and b.table_id = t.id and b.released_at is null and o.status = 'open'
       ), '[]'::jsonb)::jsonb as bills
from fnb_tables t
left join fnb_areas a on a.business_id = t.business_id and a.id = t.area_id
where t.business_id = @business_id and t.outlet_id = @outlet_id and t.id = any(@ids::uuid[]);

-- name: SnapshotTables :many
-- Bootstrap page: active tables of the outlet with an id after the cursor.
select t.id, t.outlet_id, t.area_id, a.name as area_name, t.name, t.seats, t.sort, t.archived_at,
       coalesce((
         select jsonb_agg(jsonb_build_object('order_id', b.order_id, 'role', b.role) order by b.role desc, b.assigned_at, b.order_id)
         from fnb_table_bills b join orders o on o.business_id = b.business_id and o.id = b.order_id
         where b.business_id = t.business_id and b.table_id = t.id and b.released_at is null and o.status = 'open'
       ), '[]'::jsonb)::jsonb as bills
from fnb_tables t
left join fnb_areas a on a.business_id = t.business_id and a.id = t.area_id
where t.business_id = @business_id and t.outlet_id = @outlet_id and t.archived_at is null and t.id > @after
order by t.id
limit @max_rows;

-- name: GetTable :one
select id, outlet_id, area_id, name, seats, sort, archived_at from fnb_tables
where business_id = @business_id and id = @id;

-- name: InsertTable :execrows
insert into fnb_tables (id, business_id, outlet_id, area_id, name, seats, sort)
values (@id, @business_id, @outlet_id, sqlc.narg('area_id'), @name, sqlc.narg('seats'), @sort)
on conflict (id) do nothing;

-- name: UpdateTable :execrows
update fnb_tables
set name = coalesce(sqlc.narg('name')::text, name),
    sort = coalesce(sqlc.narg('sort')::int, sort),
    seats = case when @set_seats::bool then sqlc.narg('seats')::int else seats end,
    area_id = case when @set_area::bool then sqlc.narg('area_id')::uuid else area_id end
where business_id = @business_id and id = @id and archived_at is null;

-- name: ArchiveTable :execrows
update fnb_tables set archived_at = now()
where business_id = @business_id and id = @id and archived_at is null;

-- name: CountLiveBillsOfTable :one
select count(*)::bigint
from fnb_table_bills b join orders o on o.business_id = b.business_id and o.id = b.order_id
where b.business_id = @business_id and b.table_id = @table_id and b.released_at is null and o.status = 'open';

-- name: CountActiveTables :one
select count(*)::bigint from fnb_tables
where business_id = @business_id and outlet_id = @outlet_id and archived_at is null;

-- name: LockOrder :one
select id, outlet_id, status, label from orders
where business_id = @business_id and id = @id
for update;

-- name: LiveLinksOfOrder :many
select table_id, role from fnb_table_bills
where business_id = @business_id and order_id = @order_id and released_at is null
order by role desc, assigned_at, table_id;

-- name: InsertLink :execrows
insert into fnb_table_bills (id, business_id, order_id, table_id, role, assigned_by)
values (@id, @business_id, @order_id, @table_id, @role, sqlc.narg('assigned_by'))
on conflict (business_id, order_id, table_id) where released_at is null do nothing;

-- name: SetLinkRole :exec
update fnb_table_bills set role = @role
where business_id = @business_id and order_id = @order_id and table_id = @table_id and released_at is null;

-- name: ReleaseLink :execrows
update fnb_table_bills set released_at = now(), release_reason = @reason
where business_id = @business_id and order_id = @order_id and table_id = @table_id and released_at is null;

-- name: ReleaseOrderLinks :many
-- Every table a closed bill still holds (paid, voided or split).
update fnb_table_bills set released_at = now(), release_reason = @reason
where business_id = @business_id and order_id = @order_id and released_at is null
returning table_id;

-- name: TablesOfOrders :many
select b.order_id, b.table_id, b.role, t.outlet_id
from fnb_table_bills b join fnb_tables t on t.business_id = b.business_id and t.id = b.table_id
where b.business_id = @business_id and b.order_id = any(@order_ids::uuid[]) and b.released_at is null;

-- name: GetMember :one
select m.id, m.role, m.status, m.permissions_add, m.permissions_remove,
       (m.all_outlets or exists (
            select 1 from membership_outlets mo
            where mo.membership_id = m.id and mo.outlet_id = @outlet_id)) as outlet_ok
from memberships m
where m.business_id = @business_id and m.id = @id;

-- name: InsertChangeLog :exec
insert into change_log (business_id, outlet_id, entity, entity_id, op)
values (@business_id, @outlet_id, @entity, @entity_id, @op);

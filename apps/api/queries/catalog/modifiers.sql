-- Option groups and their options (CORE-09, docs/specs/catalog.md). Always inside tenant.Tx.

-- name: InsertModifierGroup :one
insert into modifier_groups (id, business_id, name, min_select, max_select, sort)
values (@id, @business_id, @name, @min_select, @max_select, @sort)
returning *;

-- name: GetModifierGroup :one
select * from modifier_groups where business_id = @business_id and id = @id;

-- name: GetModifierGroupForUpdate :one
select * from modifier_groups where business_id = @business_id and id = @id for update;

-- name: UpdateModifierGroup :one
update modifier_groups set
    name = coalesce(sqlc.narg('name'), name),
    min_select = coalesce(sqlc.narg('min_select')::smallint, min_select),
    max_select = coalesce(sqlc.narg('max_select')::smallint, max_select),
    sort = coalesce(sqlc.narg('sort')::integer, sort),
    archived_at = case
        when sqlc.narg('archived')::boolean is null then archived_at
        when sqlc.narg('archived')::boolean then coalesce(archived_at, now())
        else null end,
    updated_at = now()
where business_id = @business_id and id = @id
returning *;

-- An option change is a change of its group: the group carries the sync entry.
-- name: TouchModifierGroup :exec
update modifier_groups set updated_at = now() where business_id = @business_id and id = @id;

-- name: ListModifierGroups :many
select * from modifier_groups
where business_id = @business_id and (@include_archived::boolean or archived_at is null)
order by sort, lower(name), id;

-- name: ListModifierGroupsByIDs :many
select * from modifier_groups
where business_id = @business_id and id = any(@ids::uuid[]);

-- Sync readers: live groups only (an archived group goes to the device as an archive).
-- name: ListLiveModifierGroupsByIDs :many
select * from modifier_groups
where business_id = @business_id and id = any(@ids::uuid[]) and archived_at is null;

-- name: SnapshotModifierGroups :many
select * from modifier_groups
where business_id = @business_id and id > @after and archived_at is null
order by id
limit @row_limit;

-- name: InsertModifier :one
insert into modifiers (id, business_id, group_id, name, price_delta, sort)
values (@id, @business_id, @group_id, @name, @price_delta, @sort)
returning *;

-- name: GetModifierForUpdate :one
select * from modifiers
where business_id = @business_id and group_id = @group_id and id = @id for update;

-- name: UpdateModifier :one
update modifiers set
    name = coalesce(sqlc.narg('name'), name),
    price_delta = coalesce(sqlc.narg('price_delta')::bigint, price_delta),
    sort = coalesce(sqlc.narg('sort')::integer, sort),
    archived_at = case
        when sqlc.narg('archived')::boolean is null then archived_at
        when sqlc.narg('archived')::boolean then coalesce(archived_at, now())
        else null end,
    updated_at = now()
where business_id = @business_id and group_id = @group_id and id = @id
returning *;

-- name: ListModifiersOfGroups :many
select * from modifiers
where business_id = @business_id and group_id = any(@group_ids::uuid[])
order by group_id, sort, lower(name), id;

-- name: CountActiveModifiers :one
select count(*) from modifiers
where business_id = @business_id and group_id = @group_id and archived_at is null;

-- name: NextModifierSort :one
select (coalesce(max(sort), -1) + 1)::integer from modifiers
where business_id = @business_id and group_id = @group_id;

-- Products whose links include the group: archiving or restoring a group changes what those
-- products show on the device.
-- name: ListProductsOfGroup :many
select product_id from product_modifier_groups
where business_id = @business_id and group_id = @group_id
order by product_id;

-- name: DeleteProductModifierGroups :exec
delete from product_modifier_groups
where business_id = @business_id and product_id = @product_id;

-- name: InsertProductModifierGroup :exec
insert into product_modifier_groups (business_id, product_id, group_id, sort)
values (@business_id, @product_id, @group_id, @sort);

-- Ready-made discounts of a business (PAR-02, docs/specs/sales.md CORE-12). Every statement runs inside the
-- tenant transaction of the business and still names it: business_id leads every index.

-- name: ListDiscountPresets :many
-- What the admin sees: every preset that is not archived, in display order.
select id, name, kind, value, scope, enabled, sort
from discount_presets
where business_id = @business_id and archived_at is null
order by sort, name, id;

-- name: ListDiscountPresetsForUpdate :many
-- The same list, locked: a change reads, checks and writes in one transaction.
select id, name, kind, value, scope, enabled, sort
from discount_presets
where business_id = @business_id and archived_at is null
order by sort, name, id
for update;

-- name: InsertDiscountPreset :execrows
insert into discount_presets (id, business_id, name, kind, value, scope, enabled, sort)
values (@id, @business_id, @name, @kind, @value, @scope, true, @sort)
on conflict do nothing;

-- name: UpdateDiscountPreset :exec
update discount_presets
set name = @name, kind = @kind, value = @value, scope = @scope, enabled = @enabled, sort = @sort, updated_at = now()
where business_id = @business_id and id = @id and archived_at is null;

-- name: ArchiveDiscountPreset :exec
update discount_presets set archived_at = now(), enabled = false, updated_at = now()
where business_id = @business_id and id = @id and archived_at is null;

-- name: EnabledDiscountPresets :many
-- What a tablet shows in the discount dialog: enabled, not archived (entity "discount_preset").
select id, name, kind, value, scope, sort
from discount_presets
where business_id = @business_id and enabled and archived_at is null
order by sort, name, id;

-- name: InsertPresetChangeLog :exec
insert into change_log (business_id, outlet_id, entity, entity_id, op)
values (@business_id, null, @entity, @entity_id, @op);

-- name: InsertPresetAuditLog :exec
insert into audit_log (business_id, actor_membership_id, actor_user_id, action, target_type, target_id, data)
values (@business_id, @actor_membership_id, @actor_user_id, @action, @target_type, @target_id, @data);

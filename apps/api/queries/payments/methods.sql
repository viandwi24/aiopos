-- Payment methods of a business (CORE-18, docs/specs/payments.md). Every statement runs inside the
-- tenant transaction of the business and still names it: business_id leads every index.

-- name: ListMethods :many
select id, code, name, kind, enabled, sort, updated_at
from payment_methods
where business_id = @business_id
order by sort, code;

-- name: ListMethodsForUpdate :many
-- The same list, locked: a change reads, checks and writes in one transaction.
select id, code, name, kind, enabled, sort, updated_at
from payment_methods
where business_id = @business_id
order by sort, code
for update;

-- name: InsertMethod :execrows
insert into payment_methods (id, business_id, code, name, kind, enabled, sort)
values (@id, @business_id, @code, @name, 'manual', true, @sort)
on conflict do nothing;

-- name: UpdateMethod :exec
update payment_methods set name = @name, enabled = @enabled, sort = @sort, updated_at = now()
where business_id = @business_id and code = @code;

-- name: EnabledMethods :many
-- What a tablet shows on the pay screen: enabled methods only (entity "payment_method").
select id, code, name, kind, sort
from payment_methods
where business_id = @business_id and enabled
order by sort, code;

-- name: InsertChangeLog :exec
insert into change_log (business_id, outlet_id, entity, entity_id, op)
values (@business_id, null, @entity, @entity_id, @op);

-- name: InsertAuditLog :exec
insert into audit_log (business_id, actor_membership_id, actor_user_id, action, target_type, target_id, data)
values (@business_id, @actor_membership_id, @actor_user_id, @action, @target_type, @target_id, @data);

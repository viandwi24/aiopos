-- Staff are memberships (docs/specs/staff.md). Called inside tenant.Tx, where RLS enforces the
-- business; business_id is still passed and must equal the transaction's.

-- name: ListStaff :many
select m.id, (m.user_id is not null)::boolean as has_login, m.display_name, m.role, m.status,
       (m.pin_hash is not null)::boolean as has_pin, m.permissions_add, m.permissions_remove,
       m.discount_limit_bp, m.all_outlets,
       coalesce((select array_agg(mo.outlet_id order by mo.outlet_id)
                 from membership_outlets mo
                 where mo.business_id = m.business_id and mo.membership_id = m.id), '{}')::uuid[] as outlet_ids
from memberships m
where m.business_id = @business_id
  and (sqlc.narg('id')::uuid is null or m.id = sqlc.narg('id'))
  -- scope_ids: the outlets of the caller (nil: all). A restricted caller sees who works in them,
  -- including people who work in every outlet.
  and (sqlc.narg('scope_ids')::uuid[] is null or m.all_outlets
       or exists (select 1 from membership_outlets mo
                  where mo.business_id = m.business_id and mo.membership_id = m.id
                    and mo.outlet_id = any(sqlc.narg('scope_ids')::uuid[])))
order by m.created_at, m.id;

-- name: GetStaffForUpdate :one
select id, (user_id is not null)::boolean as has_login, display_name, role, status, pin_hash, pin_length,
       permissions_add, permissions_remove, discount_limit_bp, all_outlets
from memberships
where business_id = @business_id and id = @id
for update;

-- name: InsertStaff :exec
insert into memberships (id, business_id, display_name, role, pin_hash, pin_length, pin_updated_at,
                         permissions_add, permissions_remove, discount_limit_bp, all_outlets, status)
values (@id, @business_id, @display_name, @role, @pin_hash, @pin_length, now(),
        @permissions_add, @permissions_remove, @discount_limit_bp, @all_outlets, 'active');

-- name: UpdateStaff :exec
update memberships
set display_name = @display_name, role = @role, status = @status,
    pin_hash = @pin_hash, pin_length = @pin_length,
    pin_updated_at = case when pin_hash is distinct from @pin_hash then now() else pin_updated_at end,
    permissions_add = @permissions_add, permissions_remove = @permissions_remove,
    discount_limit_bp = @discount_limit_bp, all_outlets = @all_outlets
where business_id = @business_id and id = @id;

-- name: DeleteStaffOutlets :exec
delete from membership_outlets where business_id = @business_id and membership_id = @membership_id;

-- name: InsertStaffOutlet :exec
insert into membership_outlets (business_id, membership_id, outlet_id)
values (@business_id, @membership_id, @outlet_id);

-- Active outlets among the ids (to refuse an id of another business or an archived outlet).
-- name: CountActiveOutlets :one
select count(*) from outlets
where business_id = @business_id and archived_at is null and id = any(@ids::uuid[]);

-- PIN hashes of the other staff, for the "PIN unique in a business" rule (a disabled person has
-- no PIN, so only people who can still sign in count). The hashes are
-- salted, so uniqueness is checked by verifying the new PIN against each (a business has a handful
-- of staff). Hold lock_staff_pins first so two requests cannot both pass.
-- name: OtherActivePinHashes :many
select pin_hash from memberships
where business_id = @business_id and pin_hash is not null and id <> @exclude_id;

-- name: LockStaffPins :exec
select pg_advisory_xact_lock(hashtextextended('staff-pin:' || @business_id::text, 0));

-- name: CountActiveOwners :one
select count(*) from memberships where business_id = @business_id and role = 'owner' and status = 'active';

-- Entity "staff" in change_log. Write this late in the transaction: the row insert takes a
-- per-business lock until commit.
-- name: InsertChange :exec
insert into change_log (business_id, entity, entity_id, op)
values (@business_id, @entity, @entity_id, @op);

-- name: InsertAudit :exec
insert into audit_log (business_id, actor_membership_id, actor_user_id, action, target_type, target_id, data)
values (@business_id, @actor_membership_id, @actor_user_id, @action, 'membership', @target_id, @data);

-- What a tablet at one outlet receives: active staff with a PIN who may work at the outlet.
-- name: ListDeviceStaffByIDs :many
select m.id, m.display_name, m.role, m.pin_hash, m.pin_length, m.pin_updated_at,
       m.permissions_add, m.permissions_remove, m.discount_limit_bp
from memberships m
where m.business_id = @business_id and m.id = any(@ids::uuid[])
  and m.status = 'active' and m.pin_hash is not null
  and (m.all_outlets or exists (select 1 from membership_outlets mo
       where mo.business_id = m.business_id and mo.membership_id = m.id and mo.outlet_id = @outlet_id));

-- name: SnapshotDeviceStaff :many
select m.id, m.display_name, m.role, m.pin_hash, m.pin_length, m.pin_updated_at,
       m.permissions_add, m.permissions_remove, m.discount_limit_bp
from memberships m
where m.business_id = @business_id and m.id > @after
  and m.status = 'active' and m.pin_hash is not null
  and (m.all_outlets or exists (select 1 from membership_outlets mo
       where mo.business_id = m.business_id and mo.membership_id = m.id and mo.outlet_id = @outlet_id))
order by m.id
limit @row_limit;

-- Businesses, their first outlet, settings preset and extra outlets (CORE-01, 02, 03).
-- Every query runs inside the tenant transaction of the business it writes, except
-- ListMembershipsOfUser, which runs in the lookup transaction of the signed-in user.

-- name: LockUserForBusinessCreate :exec
-- One account creates one business at a time, so the per-account limit cannot be passed by two
-- requests that race. The lock ends with the transaction.
select pg_advisory_xact_lock(hashtextextended(@user_id::text, 0));

-- name: UserFullName :one
select full_name from users where id = @user_id and disabled_at is null;

-- name: CountOwnedBusinesses :one
-- Businesses the account owns. Visible through the lookup policies once app.user_id is set.
select count(*)::int
from memberships m
join businesses b on b.id = m.business_id
where m.user_id = @user_id and m.role = 'owner' and b.deleted_at is null;

-- name: InsertBusiness :exec
insert into businesses (id, name, business_type, timezone, created_by)
values (@id, @name, @business_type, @timezone, @created_by);

-- name: InsertBusinessSettings :exec
-- The preset and the two cashier defaults that follow it (api.PresetDefaultsFor); tax, service charge and receipt
-- keep the column defaults.
insert into business_settings (business_id, preset, order_types_enabled, require_shift)
values (@business_id, @preset, @order_types_enabled, @require_shift);

-- name: InsertOutlet :exec
insert into outlets (id, business_id, code, name, address, phone)
values (@id, @business_id, @code, @name, @address, @phone);

-- name: InsertOwnerMembership :exec
insert into memberships (id, business_id, user_id, display_name, role, all_outlets)
values (@id, @business_id, @user_id, @display_name, 'owner', true);

-- name: ListMembershipsOfUser :many
-- The businesses an account is an active member of, oldest first. Lookup transaction of the user.
select b.id, b.name, b.business_type, b.timezone, b.plan, m.role
from memberships m
join businesses b on b.id = m.business_id
where m.user_id = @user_id and m.status = 'active' and b.deleted_at is null
order by b.created_at, b.id;

-- name: BusinessPreset :one
select preset from business_settings where business_id = @business_id;

-- name: LockBusiness :one
-- Serialises outlet creation of one business, so two requests cannot both take the last free slot.
select plan from businesses where id = @business_id and deleted_at is null for update;

-- name: CountActiveOutlets :one
select count(*)::int from outlets where business_id = @business_id and archived_at is null;

-- name: LockSettings :one
select preset from business_settings where business_id = @business_id for update;

-- name: UpdatePreset :exec
update business_settings set preset = @preset, updated_at = now() where business_id = @business_id;

-- name: InsertChangeLog :exec
insert into change_log (business_id, outlet_id, entity, entity_id, op)
values (@business_id, @outlet_id, @entity, @entity_id, @op);

-- name: InsertAuditLog :exec
insert into audit_log (business_id, actor_membership_id, actor_user_id, action, target_type, target_id, data)
values (@business_id, @actor_membership_id, @actor_user_id, @action, @target_type, @target_id, @data);

-- name: LockBusinessProfile :one
-- The name and time zone of the business, locked: a change reads, compares and writes in one transaction.
select name, business_type, timezone, plan from businesses where id = @business_id and deleted_at is null for update;

-- name: UpdateBusinessProfile :exec
-- Whoever runs this also writes change_log entity "settings": tablets print the name and use the zone.
update businesses set name = @name, timezone = @timezone where id = @business_id;

-- name: LockOutletRow :one
select id, code, name, address, phone, archived_at
from outlets where business_id = @business_id and id = @outlet_id for update;

-- name: UpdateOutletProfile :exec
-- Whoever runs this also writes change_log entity "settings": tablets print name, address and phone.
update outlets set name = @name, address = @address, phone = @phone
where business_id = @business_id and id = @outlet_id;

-- name: SetOutletArchived :exec
-- archived_at null restores the outlet. Outlets are never deleted (CORE-03).
update outlets set archived_at = sqlc.narg('archived_at')::timestamptz
where business_id = @business_id and id = @outlet_id;

-- name: RevokeOutletDevices :many
-- Archiving an outlet cuts off its tablets in the same transaction (CORE-03). Only active devices: a
-- device revoked before keeps its own revoked_at.
update devices set revoked_at = @now::timestamptz
where business_id = @business_id and outlet_id = @outlet_id and revoked_at is null
returning id, code;

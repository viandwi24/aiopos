-- Devices and pairing codes (docs/specs/devices.md). Everything runs in tenant.Tx of one business.
-- device_pairing_codes has no row level security (it is looked up before the business is known,
-- platform/auth does that), so every statement here names the business itself.

-- name: OutletForCodeCreation :one
-- The outlet must exist in the business and be active. Whether the caller may work in it is the
-- outlet scope (platform/auth OutletScope), checked before this runs.
select o.id
from outlets o
where o.id = @outlet_id
  and o.business_id = @business_id
  and o.archived_at is null;

-- name: DeleteStalePairingCodes :exec
-- Housekeeping on every new code: a code that ended a day ago is of no use to anyone.
delete from device_pairing_codes where expires_at < @before;

-- name: InsertPairingCode :exec
insert into device_pairing_codes (code_hash, business_id, outlet_id, role, created_by, expires_at, exit_pin_hash)
values (@code_hash, @business_id, @outlet_id, @role, @created_by, @expires_at, sqlc.narg('exit_pin_hash'));

-- name: ConsumePairingCode :one
-- Uses the code up, once. No row: it was used or expired between the lookup and now. The kiosk exit PIN hash
-- (it goes to the tablet once) is cleared from the row as the code is used, so no second copy stays (review m7).
with c as (
    select d.code_hash, d.exit_pin_hash from device_pairing_codes d
    where d.code_hash = @code_hash and d.business_id = @business_id and d.used_at is null and d.expires_at > @now::timestamptz
    for update of d
)
update device_pairing_codes p
set used_at = @now::timestamptz, used_by_device = @device_id, exit_pin_hash = null
from c
where p.code_hash = c.code_hash and p.business_id = @business_id
returning p.outlet_id, p.role, p.created_by, c.exit_pin_hash;

-- name: LockOutlet :one
-- Serialises pairing in one outlet, so two tablets never take the same short code. The outlet code
-- (KMG) goes back to the tablet, which needs it for receipt numbers before its first sync.
select id, code from outlets where id = @outlet_id and business_id = @business_id and archived_at is null for update;

-- name: NextDeviceNumber :one
select (coalesce(max(substring(code from 2)::int), 0) + 1)::int as next_number
from devices where outlet_id = @outlet_id;

-- name: InsertDevice :exec
insert into devices (id, business_id, outlet_id, code, name, role, platform, app_version, token_hash, paired_by, paired_at)
values (@id, @business_id, @outlet_id, @code, @name, @role, @platform, @app_version, @token_hash, @paired_by, @paired_at);

-- name: InsertCashDrawer :one
insert into cash_drawers (id, business_id, outlet_id, name, device_id)
values (@id, @business_id, @outlet_id, @name, @device_id)
returning id;

-- name: ListDevices :many
select d.id, d.outlet_id, d.code, d.name, d.role, d.platform, d.app_version, d.paired_at, d.last_seen_at,
       d.last_push_at, d.last_pull_at, d.pending_mutations, d.revoked_at,
       -- Re-installed: a newer active device of the same outlet, name, role and platform (a guess from
       -- the name; the server cannot know). Only an active device is "replaced": revoking it ends the notice.
       coalesce((select n.id from devices n
         where d.revoked_at is null and n.business_id = d.business_id and n.outlet_id = d.outlet_id
           and n.id <> d.id and n.revoked_at is null and n.paired_at > d.paired_at
           and n.role = d.role and n.platform = d.platform and lower(btrim(n.name)) = lower(btrim(d.name))
         order by n.paired_at desc, n.id limit 1), '00000000-0000-0000-0000-000000000000'::uuid)::uuid as replaced_by_device_id, -- nil uuid: none
       (select count(*) from sync_held_mutations h
         where h.business_id = d.business_id and h.device_id = d.id and h.status = 'held')::int as held_mutations
from devices d
where d.business_id = @business_id
  -- outlet_ids: the outlets the caller may see (nil: all), see platform/auth OutletScope.Filter.
  and (sqlc.narg('outlet_ids')::uuid[] is null or d.outlet_id = any(sqlc.narg('outlet_ids')::uuid[]))
order by d.paired_at desc, d.id;

-- name: ReinstallCandidates :many
-- Active devices of the outlet that a new device with this name, role and platform may replace.
select id, code, pending_mutations
from devices
where business_id = @business_id and outlet_id = @outlet_id and revoked_at is null and id <> @new_device_id
  and role = @role and platform = @platform and lower(btrim(name)) = lower(btrim(@name::text))
order by paired_at, id;

-- name: RevokeDevice :one
-- Only an active device: a second call finds nothing and changes nothing.
update devices
set revoked_at = @now::timestamptz
where id = @id and business_id = @business_id and revoked_at is null
returning outlet_id, code;

-- name: DeviceOutlet :one
select outlet_id from devices where id = @id and business_id = @business_id;

-- name: InsertDeviceAudit :exec
insert into audit_log (business_id, actor_membership_id, actor_user_id, device_id, action, target_type, target_id, data)
values (@business_id, @actor_membership_id, @actor_user_id, @device_id, @action, 'device', @target_id, @data);

-- name: CountActiveDevicesInOutlet :one
-- A tablet may enrol itself only in an outlet that has no active device yet (US-013).
select count(*)::int from devices where outlet_id = @outlet_id and revoked_at is null;

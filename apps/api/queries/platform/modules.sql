-- business_modules: which modules a business has switched on (docs/architecture/module-system.md
-- section 4). Called inside tenant.Tx. A trial counts as active until trial_ends_at.

-- name: GetBusinessModuleForUpdate :one
select business_id, module_key, status, trial_ends_at, enabled_at, disabled_at, settings, paid_until
from business_modules
where business_id = @business_id and module_key = @module_key
for update;

-- name: UpsertBusinessModule :one
insert into business_modules (business_id, module_key, status, trial_ends_at, enabled_at, disabled_at, paid_until)
values (@business_id, @module_key, @status, @trial_ends_at, @enabled_at, @disabled_at, @paid_until)
on conflict (business_id, module_key) do update
   set status = excluded.status,
       trial_ends_at = excluded.trial_ends_at,
       enabled_at = excluded.enabled_at,
       disabled_at = excluded.disabled_at,
       paid_until = excluded.paid_until
returning business_id, module_key, status, trial_ends_at, enabled_at, disabled_at, settings, paid_until;

-- name: ListBusinessModules :many
select business_id, module_key, status, trial_ends_at, enabled_at, disabled_at, settings, paid_until
from business_modules
where business_id = @business_id
order by module_key;

-- name: ActiveModuleKeys :many
-- A paid module is active until paid_until (null: not metered, see 0033_billing.sql).
select module_key
from business_modules
where business_id = @business_id
  and ((status = 'active' and (paid_until is null or paid_until > @now::timestamptz)) or (status = 'trial' and (trial_ends_at is null or trial_ends_at > @now::timestamptz)))
order by module_key;

-- name: DeviceModules :many
-- The modules a tablet may run at @now, with the end of their trial or paid period (null: no end), so
-- a tablet that stays offline can turn a module off by itself when it is over.
select module_key, status, trial_ends_at, paid_until
from business_modules
where business_id = @business_id
  and ((status = 'active' and (paid_until is null or paid_until > @now::timestamptz)) or (status = 'trial' and (trial_ends_at is null or trial_ends_at > @now::timestamptz)))
order by module_key;

-- name: InsertChangeLog :exec
insert into change_log (business_id, outlet_id, entity, entity_id, op)
values (@business_id, @outlet_id, @entity, @entity_id, @op);

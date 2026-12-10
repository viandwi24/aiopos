-- Audit log: append-only (a trigger forbids update and delete). Called inside tenant.Tx, where
-- RLS enforces the business; business_id is still passed and must equal the transaction's.

-- name: InsertAuditLog :one
insert into audit_log (
    business_id, actor_membership_id, actor_user_id, approved_by, device_id,
    action, target_type, target_id, data
) values (
    @business_id, @actor_membership_id, @actor_user_id, @approved_by, @device_id,
    @action, @target_type, @target_id, @data
)
returning id, created_at;

-- name: ListAuditLog :many
select id, business_id, actor_membership_id, actor_user_id, approved_by, device_id,
       action, target_type, target_id, data, created_at
from audit_log
where business_id = @business_id
  and (sqlc.narg('before_id')::bigint is null or id < sqlc.narg('before_id'))
order by id desc
limit @row_limit;

-- name: SearchAuditLog :many
-- The audit viewer (CORE-35, US-150): newest first, paged by id. The outlet of an entry is the
-- outlet named in its data, else the outlet it targets, else the outlet of its device; entries with
-- none are business-wide. outlet_ids (scope of a restricted member) keeps only entries of those
-- outlets; null means every entry.
with e as (
    select a.id, a.actor_membership_id, a.actor_user_id, a.approved_by, a.device_id,
           a.action, a.target_type, a.target_id, a.data, a.created_at,
           coalesce(
               case when a.data->>'outlet_id' ~* '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
                    then (a.data->>'outlet_id')::uuid end,
               case when a.target_type = 'outlet' then a.target_id end,
               d.outlet_id
           ) as outlet_id,
           d.code as device_code, d.name as device_name
    from audit_log a
    left join devices d on d.business_id = a.business_id and d.id = a.device_id
    where a.business_id = @business_id
      and (sqlc.narg('before_id')::bigint is null or a.id < sqlc.narg('before_id'))
      and (sqlc.narg('from_at')::timestamptz is null or a.created_at >= sqlc.narg('from_at'))
      and (sqlc.narg('to_at')::timestamptz is null or a.created_at < sqlc.narg('to_at'))
      and (sqlc.narg('action')::text is null or a.action = sqlc.narg('action'))
      and (sqlc.narg('target_type')::text is null or a.target_type = sqlc.narg('target_type'))
      and (sqlc.narg('actor_membership_id')::uuid is null
           or a.actor_membership_id = sqlc.narg('actor_membership_id')
           or a.approved_by = sqlc.narg('actor_membership_id'))
)
select e.id, e.actor_membership_id, e.actor_user_id, e.approved_by, e.device_id, e.action,
       e.target_type, e.target_id, e.data, e.created_at, o.id as outlet_id,
       e.device_code, e.device_name,
       actor.display_name as actor_name, approver.display_name as approver_name,
       o.name as outlet_name
from e
left join memberships actor on actor.business_id = @business_id and actor.id = e.actor_membership_id
left join memberships approver on approver.business_id = @business_id and approver.id = e.approved_by
left join outlets o on o.business_id = @business_id and o.id = e.outlet_id
where (sqlc.narg('outlet_id')::uuid is null or e.outlet_id = sqlc.narg('outlet_id'))
  and (sqlc.narg('outlet_ids')::uuid[] is null or e.outlet_id = any(sqlc.narg('outlet_ids')::uuid[]))
order by e.id desc
limit @row_limit;

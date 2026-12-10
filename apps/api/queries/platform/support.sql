-- Temporary support access (US-152). Called inside tenant.Tx; RLS enforces the business.

-- name: InsertSupportGrant :one
insert into support_access_grants (id, business_id, granted_by, granted_by_user, note, starts_at, expires_at)
values (@id, @business_id, @granted_by, @granted_by_user, @note, @starts_at, @expires_at)
returning id, granted_by, access, note, starts_at, expires_at, revoked_at, revoked_by, created_at;

-- name: ListSupportGrants :many
select g.id, g.granted_by, g.access, g.note, g.starts_at, g.expires_at, g.revoked_at, g.revoked_by, g.created_at,
       gm.display_name as granted_by_name, rm.display_name as revoked_by_name
from support_access_grants g
left join memberships gm on gm.business_id = g.business_id and gm.id = g.granted_by
left join memberships rm on rm.business_id = g.business_id and rm.id = g.revoked_by
where g.business_id = @business_id
order by g.created_at desc, g.id desc
limit @row_limit;

-- name: GetSupportGrantForUpdate :one
select id, granted_by, access, note, starts_at, expires_at, revoked_at, revoked_by, created_at
from support_access_grants
where business_id = @business_id and id = @id
for update;

-- name: RevokeSupportGrant :exec
update support_access_grants
set revoked_at = @revoked_at, revoked_by = @revoked_by
where business_id = @business_id and id = @id and revoked_at is null;

-- name: ActiveSupportGrants :many
-- Grants open at @at: not revoked and at between starts_at and expires_at.
select id, granted_by, access, note, starts_at, expires_at, revoked_at, revoked_by, created_at
from support_access_grants
where business_id = @business_id and revoked_at is null and starts_at <= @at and expires_at > @at
order by expires_at desc;

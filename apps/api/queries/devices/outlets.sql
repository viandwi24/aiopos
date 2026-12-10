-- name: ListOutletsInScope :many
-- The outlets of the business, narrowed to outlet_ids unless it is null (all outlets are in scope).
-- Archived ones only when include_archived. The scope itself is decided in platform/auth
-- OutletScope, not here.
select o.id, o.name, o.code, o.address, o.phone, o.archived_at
from outlets o
where o.business_id = @business_id
  and (@include_archived::boolean or o.archived_at is null)
  and (sqlc.narg('outlet_ids')::uuid[] is null or o.id = any(sqlc.narg('outlet_ids')::uuid[]))
order by o.code, o.id;

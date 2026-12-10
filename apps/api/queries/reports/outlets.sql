-- Outlets as the multi-outlet reports list them (PKG-01). outlet_ids null = every outlet.

-- name: ReportOutlets :many
select id, name, (archived_at is not null)::boolean as archived
from outlets
where business_id = @business_id
  and (sqlc.narg(outlet_ids)::uuid[] is null or id = any(sqlc.narg(outlet_ids)::uuid[]))
order by (archived_at is not null), name, id;

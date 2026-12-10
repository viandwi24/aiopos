-- Full data exports (CORE-36). Called inside tenant.Tx; RLS enforces the business.

-- name: InsertDataExport :one
insert into data_exports (id, business_id, requested_by, requested_by_user, created_at)
values (@id, @business_id, @requested_by, @requested_by_user, @created_at)
returning id, requested_by, status, file_name, file_size, row_counts, error, created_at, finished_at, expires_at;

-- name: GetDataExport :one
select id, requested_by, status, file_name, file_size, row_counts, error, created_at, finished_at, expires_at
from data_exports
where business_id = @business_id and id = @id;

-- name: ListDataExports :many
select id, requested_by, status, file_name, file_size, row_counts, error, created_at, finished_at, expires_at
from data_exports
where business_id = @business_id
order by created_at desc, id desc
limit @row_limit;

-- name: PendingDataExport :one
-- The export still being built, if any (one at a time per business). A pending row older than
-- stale_after was cut off by a restart and does not count.
select id from data_exports
where business_id = @business_id and status = 'pending' and created_at > @stale_after
order by created_at desc
limit 1;

-- name: FinishDataExport :exec
update data_exports
set status = 'ready', file_name = @file_name, file_size = @file_size, file_sha256 = @file_sha256,
    content = @content, row_counts = @row_counts, finished_at = now(), expires_at = @expires_at
where business_id = @business_id and id = @id and status = 'pending';

-- name: FailDataExport :exec
update data_exports
set status = 'failed', error = @error, finished_at = now()
where business_id = @business_id and id = @id and status = 'pending';

-- name: GetDataExportFile :one
select id, status, file_name, content, expires_at
from data_exports
where business_id = @business_id and id = @id;

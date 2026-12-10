-- Uploaded files (PAR-01, docs/specs/platform.md "Penyimpanan berkas"). Every call runs in tenant.Tx.

-- name: InsertFile :one
insert into files (id, business_id, kind, storage_key, thumb_key, content_type, bytes, thumb_bytes, width, height, sha256, created_by)
values (@id, @business_id, @kind, @storage_key, @thumb_key, @content_type, @bytes, @thumb_bytes, @width, @height, @sha256, @created_by)
returning id, kind, storage_key, thumb_key, content_type, bytes, thumb_bytes, width, height, sha256, created_at;

-- name: GetFile :one
select id, kind, storage_key, thumb_key, content_type, bytes, thumb_bytes, width, height, sha256, created_at
from files
where business_id = @business_id and id = @id and archived_at is null;

-- name: StorageUsage :one
-- Bytes in use (full image plus thumbnail of EVERY row, archived included: the bytes stay in storage until a cleanup
-- really deletes them), count of files still in use, and the quota.
select coalesce(sum(f.bytes + f.thumb_bytes), 0)::bigint as used_bytes,
       (count(f.id) filter (where f.archived_at is null))::bigint as file_count,
       (select s.storage_quota_bytes from business_settings s where s.business_id = @business_id) as quota_bytes
from files f
where f.business_id = @business_id;

-- name: LockBusinessSettingsRow :exec
-- Serialises uploads of one business so two of them cannot both pass the quota check.
select 1 from business_settings where business_id = @business_id for update;

-- name: SetLogoFile :exec
update business_settings set logo_file_id = @logo_file_id, updated_at = now() where business_id = @business_id;

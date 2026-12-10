-- Public API keys, outgoing webhooks and their deliveries (docs/specs/public-api.md). Every query runs inside a
-- tenant transaction; business_id is still passed so keys stay tight.

-- name: InsertAPIKey :one
insert into api_keys (id, business_id, name, prefix, key_hash, scopes, rate_limit_per_min, created_by)
values (@id, @business_id, @name, @prefix, @key_hash, @scopes, @rate_limit_per_min, @created_by)
returning *;

-- name: ListAPIKeys :many
select * from api_keys where business_id = @business_id
order by created_at desc, id desc;

-- name: GetAPIKey :one
select * from api_keys where business_id = @business_id and id = @id;

-- name: CountActiveAPIKeys :one
select count(*)::bigint from api_keys where business_id = @business_id and revoked_at is null;

-- name: RevokeAPIKey :one
update api_keys set revoked_at = now(), revoked_by = @revoked_by
where business_id = @business_id and id = @id and revoked_at is null
returning *;

-- name: TouchAPIKey :exec
update api_keys set last_used_at = now()
where business_id = @business_id and id = @id and (last_used_at is null or last_used_at < now() - interval '1 minute');

-- name: InsertWebhook :one
insert into webhook_endpoints (id, business_id, url, description, event_types, secret_enc, secret_hint, created_by)
values (@id, @business_id, @url, @description, @event_types, @secret_enc, @secret_hint, @created_by)
returning *;

-- name: ListWebhooks :many
select * from webhook_endpoints where business_id = @business_id order by created_at, id;

-- name: GetWebhook :one
select * from webhook_endpoints where business_id = @business_id and id = @id;

-- name: GetWebhookSecret :one
select secret_enc from webhook_endpoints where business_id = @business_id and id = @id;

-- name: CountWebhooks :one
select count(*)::bigint from webhook_endpoints where business_id = @business_id;

-- name: UpdateWebhook :one
update webhook_endpoints set
    url = coalesce(sqlc.narg('url')::text, url),
    description = coalesce(sqlc.narg('description')::text, description),
    event_types = coalesce(sqlc.narg('event_types')::text[], event_types),
    updated_at = now()
where business_id = @business_id and id = @id
returning *;

-- name: SetWebhookStatus :one
update webhook_endpoints set
    status = @status::text,
    disabled_reason = case when @status::text = 'disabled' then @reason::text else null end,
    disabled_at = case when @status::text = 'disabled' then now() else null end,
    consecutive_failures = case when @status::text = 'active' then 0 else consecutive_failures end,
    updated_at = now()
where business_id = @business_id and id = @id
returning *;

-- name: RotateWebhookSecret :one
update webhook_endpoints set secret_enc = @secret_enc, secret_hint = @secret_hint, updated_at = now()
where business_id = @business_id and id = @id
returning *;

-- name: ActiveWebhooksForEvent :many
select id from webhook_endpoints
where business_id = @business_id and status = 'active' and @event_type::text = any (event_types)
order by id;

-- name: ResetWebhookFailures :exec
update webhook_endpoints set consecutive_failures = 0
where business_id = @business_id and id = @id and consecutive_failures <> 0;

-- name: BumpWebhookFailures :one
update webhook_endpoints set consecutive_failures = consecutive_failures + 1
where business_id = @business_id and id = @id
returning consecutive_failures, status;

-- name: InsertDelivery :execrows
insert into webhook_deliveries (id, business_id, endpoint_id, event_id, event_type, payload, next_attempt_at)
values (@id, @business_id, @endpoint_id, @event_id, @event_type, @payload, @next_attempt_at)
on conflict (endpoint_id, event_id) do nothing;

-- name: ListDeliveries :many
select * from webhook_deliveries
where business_id = @business_id and endpoint_id = @endpoint_id
  and (sqlc.narg('before_id')::uuid is null or id < sqlc.narg('before_id'))
order by id desc
limit @row_limit;

-- name: GetDelivery :one
select * from webhook_deliveries where business_id = @business_id and id = @id;

-- name: ListAttempts :many
select delivery_id, attempt_no, started_at, duration_ms, status_code, error_code
from webhook_delivery_attempts
where business_id = @business_id and delivery_id = any (@delivery_ids::uuid[])
order by delivery_id, attempt_no desc;

-- name: InsertAttempt :exec
insert into webhook_delivery_attempts (id, business_id, delivery_id, attempt_no, started_at, duration_ms, status_code, error_code)
values (@id, @business_id, @delivery_id, @attempt_no, @started_at, @duration_ms, @status_code, @error_code);

-- The lease: a claimed delivery is pushed to lease_until so another worker (or the next pass) leaves it alone while
-- the HTTP call runs outside the transaction. A crash simply lets the lease expire.
-- name: ClaimDueDeliveries :many
update webhook_deliveries d set leased_until = @lease_until, updated_at = now()
where d.business_id = @business_id and d.id in (
    select x.id from webhook_deliveries x
    join webhook_endpoints e on e.business_id = x.business_id and e.id = x.endpoint_id
    where x.business_id = @business_id and x.status in ('pending', 'failed')
      and x.next_attempt_at <= @now and (x.leased_until is null or x.leased_until <= @now) and e.status = 'active'
    order by x.next_attempt_at
    limit @batch
    for update of x skip locked)
returning d.id, d.endpoint_id, d.event_id, d.event_type, d.payload, d.attempts;

-- name: SaveDeliveryResult :exec
update webhook_deliveries set
    status = @status, attempts = @attempts, next_attempt_at = @next_attempt_at, leased_until = null,
    last_status_code = @last_status_code, last_error = @last_error,
    delivered_at = @delivered_at, updated_at = now()
where business_id = @business_id and id = @id;

-- name: ResendDelivery :one
update webhook_deliveries set status = 'pending', attempts = 0, next_attempt_at = @now, leased_until = null,
    last_status_code = null, last_error = null, delivered_at = null, updated_at = now()
where business_id = @business_id and id = @id and status <> 'pending'
  and (leased_until is null or leased_until <= @now)
returning *;

-- name: DeliveryPayload :one
select payload from webhook_deliveries where business_id = @business_id and id = @id;

-- name: InsertAuditLog :one
insert into audit_log (business_id, actor_membership_id, actor_user_id, action, target_type, target_id, data)
values (@business_id, @actor_membership_id, @actor_user_id, @action, @target_type, @target_id, @data)
returning id, created_at;

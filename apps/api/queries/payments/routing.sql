-- Provider routes and charge attempts (PKG-03), docs/specs/payments.md. Every statement runs in the
-- tenant transaction of the business and still names it.

-- name: ListRoutes :many
-- The business-wide routes (outlet_id null) of every method, primary (priority 1) first.
select method_code, provider_code, priority, fallback_on
from payment_routes
where business_id = @business_id and outlet_id is null and enabled
order by method_code, priority;

-- name: ListRoutesForMethod :many
select method_code, provider_code, priority, fallback_on
from payment_routes
where business_id = @business_id and outlet_id is null and enabled and method_code = @method_code
order by priority;

-- name: DeleteRoutesForMethod :exec
-- Routes are configuration, replaced as a whole; they are not transaction data.
delete from payment_routes
where business_id = @business_id and outlet_id is null and method_code = @method_code;

-- name: InsertRoute :exec
insert into payment_routes (business_id, outlet_id, method_code, provider_code, priority, enabled, fallback_on)
values (@business_id, null, @method_code, @provider_code, @priority, true, @fallback_on);

-- name: ListQRISMethods :many
select code, name, enabled from payment_methods
where business_id = @business_id and kind = 'qris'
order by sort, code;

-- name: SwitchIntentProvider :one
-- Moves a pending intent that has no charge yet to the fallback provider. Never after a charge exists.
update payment_intents set provider_code = @provider_code, updated_at = now()
where business_id = @business_id and id = @id and status = 'pending' and provider_ref is null
returning *;

-- name: InsertAttempt :exec
insert into payment_intent_attempts (id, business_id, intent_id, seq, provider_code, role, outcome, detail)
values (@id, @business_id, @intent_id, @seq, @provider_code, @role, @outcome, sqlc.narg('detail'));

-- name: ListAttempts :many
select * from payment_intent_attempts
where business_id = @business_id and intent_id = @intent_id
order by seq;

-- name: LastAttemptSeq :one
select coalesce(max(seq), 0)::int from payment_intent_attempts
where business_id = @business_id and intent_id = @intent_id;

-- name: DeleteRoutesToProvider :many
-- A business-wide route that names a provider the business can no longer use is removed (the method falls back to the
-- server default, which the owner sees on the routes screen); returns the methods it was for.
delete from payment_routes
where business_id = @business_id and outlet_id is null and provider_code = @provider_code
returning method_code;

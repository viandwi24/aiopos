-- Provider refunds (CORE-38, migration 0072): the server's queue and ledger of asking the provider to give money
-- back for a refund the cashier already recorded (docs/architecture/payments.md section 5).

-- name: ListQRISMethodCodes :many
select code from payment_methods where business_id = @business_id and kind = 'qris';

-- name: ListCapturedIntentsOfOrder :many
-- The QRIS charges that were paid for an order, oldest first, with what the provider has already been asked to
-- give back (failed and needs_attention asks do not count: that money did not leave).
select i.id, i.provider_code, i.provider_ref, i.captured_amount,
       coalesce((select sum(r.amount) from payment_provider_refunds r
                 where r.business_id = i.business_id and r.intent_id = i.id
                   and r.status in ('queued', 'pending', 'succeeded')), 0)::bigint as asked
from payment_intents i
where i.business_id = @business_id and i.order_id = @order_id and i.status = 'captured'
  and i.provider_ref is not null and i.captured_amount is not null
order by i.captured_at, i.id;

-- name: InsertProviderRefund :execrows
insert into payment_provider_refunds (id, business_id, refund_id, intent_id, provider_code, provider_ref, amount, attempt, next_attempt_at)
values (@id, @business_id, @refund_id, @intent_id, @provider_code, @provider_ref, @amount, @attempt, @next_attempt_at)
on conflict do nothing;

-- name: ClaimDueProviderRefunds :many
-- Leases a batch for one worker; the lease expires by itself if the worker dies.
update payment_provider_refunds r set leased_until = @lease_until, updated_at = now()
where r.business_id = @business_id and r.id in (
    select d.id from payment_provider_refunds d
    where d.business_id = @business_id and d.status in ('queued', 'pending') and d.next_attempt_at <= @now
      and (d.leased_until is null or d.leased_until <= @now)
    order by d.next_attempt_at limit @batch
    for update skip locked)
returning r.*;

-- name: FinishProviderRefund :exec
update payment_provider_refunds set status = @status, provider_refund_ref = coalesce(@provider_refund_ref, provider_refund_ref),
    definite = @definite, attempts = attempts + @attempts_added, next_attempt_at = @next_attempt_at, last_error = @last_error,
    leased_until = null, updated_at = now()
where business_id = @business_id and id = @id;

-- name: ListProviderRefunds :many
select * from payment_provider_refunds
where business_id = @business_id and (@status::text = '' or status = @status::text)
order by created_at desc, id limit @max_rows;

-- name: ListProviderRefundsOfRefund :many
select * from payment_provider_refunds where business_id = @business_id and refund_id = @refund_id order by created_at, id;

-- name: GetProviderRefundForUpdate :one
select * from payment_provider_refunds where business_id = @business_id and id = @id for update;

-- name: SetProviderRefundRetried :exec
-- The ask ended with a definite answer and a new attempt row took over; this one stays as history.
update payment_provider_refunds set status = 'retried', leased_until = null, updated_at = now()
where business_id = @business_id and id = @id;

-- name: RequeueProviderRefund :exec
-- Same ask again with the same key: only for rows whose outcome the provider never made definite.
update payment_provider_refunds set status = 'queued', next_attempt_at = @now, leased_until = null, last_error = null, updated_at = now()
where business_id = @business_id and id = @id and status = 'needs_attention' and not definite;

-- name: CountProviderRefundsNeedingAttention :one
select count(*) from payment_provider_refunds where business_id = @business_id and status = 'needs_attention';

-- name: MaxProviderRefundAttempt :one
select coalesce(max(attempt), 0)::int from payment_provider_refunds where business_id = @business_id and refund_id = @refund_id and intent_id = @intent_id;

-- name: ListRefundOrders :many
-- The order (and its receipt number) each refund was recorded on, so the owner's list can link to it.
select r.id as refund_id, r.order_id, o.number as order_number
from refunds r join orders o on o.business_id = r.business_id and o.id = r.order_id
where r.business_id = @business_id and r.id = any(@refund_ids::uuid[]);

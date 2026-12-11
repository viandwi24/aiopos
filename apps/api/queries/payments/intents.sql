-- QRIS payment intents (CORE-17) and orphan payments (US-064), docs/specs/payments.md. Every
-- statement runs in the tenant transaction of the business and still names it, except
-- LookupIntentByProviderRef, which runs in tenant.LookupTx for a verified webhook.

-- name: InsertIntent :execrows
insert into payment_intents (
    id, business_id, outlet_id, device_id, order_id, method_code, provider_code, amount, status,
    expires_at, created_by, created_at, updated_at)
values (
    @id, @business_id, @outlet_id, @device_id, @order_id, @method_code, @provider_code, @amount, 'pending',
    @expires_at, @created_by, now(), now())
on conflict do nothing;

-- name: GetIntent :one
select * from payment_intents
where business_id = @business_id and id = @id;

-- name: GetIntentForUpdate :one
select * from payment_intents
where business_id = @business_id and id = @id
for update;

-- name: SetIntentCharge :one
-- The provider's charge for an intent: its reference and the QR payload. Only the provider the intent
-- belongs to now may store one: a charge from a provider the intent has moved away from is refused here.
update payment_intents set provider_ref = @provider_ref, qr_payload = @qr_payload, qr_expires_at = sqlc.narg('qr_expires_at'), updated_at = now()
where business_id = @business_id and id = @id and provider_ref is null and provider_code = @provider_code
returning *;

-- name: CaptureIntent :one
-- Money arrived. A closed intent (cancelled, expired, failed) still captures, as late money: an
-- orphan payment, never dropped (CORE-17 rule 6). Already captured: no row, nothing changes.
update payment_intents
set status = 'captured', captured_amount = @captured_amount, captured_at = @captured_at,
    late_capture = (status <> 'pending'), updated_at = now()
where business_id = @business_id and id = @id and status <> 'captured'
returning *;

-- name: CloseIntent :one
-- A pending intent becomes cancelled, expired or failed.
update payment_intents set status = @status, closed_at = now(), updated_at = now()
where business_id = @business_id and id = @id and status = 'pending'
returning *;

-- name: ExpireDueIntents :many
-- Pending intents past their expiry in this business (lazy expiry on read, and the sweep job).
update payment_intents set status = 'expired', closed_at = now(), updated_at = now()
where business_id = @business_id and status = 'pending' and expires_at <= now()
returning *;

-- name: ListIntents :many
-- The admin list, newest first, keyset on (created_at, id). outlet_ids null: every outlet.
select * from payment_intents
where business_id = @business_id
  and (sqlc.narg('status')::text is null or status = sqlc.narg('status')::text)
  and (sqlc.narg('outlet_ids')::uuid[] is null or outlet_id = any(sqlc.narg('outlet_ids')::uuid[]))
  and (sqlc.narg('before_at')::timestamptz is null
       or (created_at, id) < (sqlc.narg('before_at')::timestamptz, sqlc.narg('before_id')::uuid))
order by created_at desc, id desc
limit @lim;

-- name: ListUnresolvedOrphans :many
-- Captured money that no sale uses and the owner has not settled: paid after the intent closed,
-- a different amount than asked, or unattached longer than the grace period.
select i.* from payment_intents i
where i.business_id = @business_id and i.status = 'captured' and i.payment_id is null
  and (i.late_capture or i.captured_amount <> i.amount or i.captured_at < @unattached_before)
  and (sqlc.narg('outlet_ids')::uuid[] is null or i.outlet_id = any(sqlc.narg('outlet_ids')::uuid[]))
  and not exists (
      select 1 from payment_orphan_resolutions r where r.business_id = i.business_id and r.intent_id = i.id)
order by i.captured_at desc, i.id desc
limit 500;

-- name: ListResolvedOrphans :many
select sqlc.embed(i), r.action, r.order_id as resolved_order_id, r.payment_id as resolved_payment_id,
       r.note, r.resolved_by, r.resolved_at
from payment_orphan_resolutions r
join payment_intents i on i.business_id = r.business_id and i.id = r.intent_id
where r.business_id = @business_id
  and (sqlc.narg('outlet_ids')::uuid[] is null or i.outlet_id = any(sqlc.narg('outlet_ids')::uuid[]))
order by r.resolved_at desc, r.id desc
limit 500;

-- name: GetResolution :one
select * from payment_orphan_resolutions
where business_id = @business_id and intent_id = @intent_id;

-- name: InsertResolution :exec
insert into payment_orphan_resolutions (id, business_id, intent_id, action, order_id, payment_id, note, resolved_by)
values (@id, @business_id, @intent_id, @action, @order_id, @payment_id, @note, @resolved_by);

-- name: GetOrderForLink :one
-- The order an orphan payment is linked to, locked: its outlet and status.
select id, outlet_id, status, total, paid_total from orders
where business_id = @business_id and id = @id
for update;

-- name: InsertLinkedPayment :exec
-- The QRIS payment of a settled orphan, on the order the owner chose. No shift: the money never
-- went through a drawer, and it arrived outside any till session.
insert into payments (
    id, business_id, outlet_id, device_id, shift_id, order_id, method_code, provider_code, amount,
    reference, intent_id, created_by, created_at)
values (
    @id, @business_id, @outlet_id, null, null, @order_id, @method_code, @provider_code, @amount,
    @reference, @intent_id, @created_by, @created_at);

-- name: AddLinkedPaid :exec
-- The linked payment counts toward the order's paid total; ext keeps the trace.
update orders set paid_total = paid_total + @amount, ext = ext || @ext::jsonb, version = version + 1
where business_id = @business_id and id = @id;

-- name: SetIntentPayment :execrows
update payment_intents set payment_id = @payment_id, updated_at = now()
where business_id = @business_id and id = @id and payment_id is null;

-- name: GetMemberStatus :one
select status from memberships
where business_id = @business_id and id = @id;

-- name: GetMethodKind :one
select kind, enabled from payment_methods
where business_id = @business_id and code = @code;

-- name: LookupIntentByProviderRef :one
-- Runs in tenant.LookupTx (policy payment_intent_provider_lookup): the business of a verified webhook.
select business_id, id from payment_intents
where provider_code = @provider_code and provider_ref = @provider_ref;

-- name: InsertInbox :one
-- Webhook inbox (global, no RLS): stored before anything else; a duplicate returns no row.
insert into payment_webhook_inbox (provider_code, provider_event_id, signature_valid, payload, error)
values (@provider_code, @provider_event_id, @signature_valid, @payload, sqlc.narg('error'))
on conflict (provider_code, provider_event_id) do nothing
returning id;

-- name: GetInboxByEvent :one
select id, processed_at from payment_webhook_inbox
where provider_code = @provider_code and provider_event_id = @provider_event_id;

-- name: FinishInbox :exec
update payment_webhook_inbox
set processed_at = now(), business_id = sqlc.narg('business_id'), intent_id = sqlc.narg('intent_id'), error = sqlc.narg('error')
where id = @id;

-- name: RenewIntentQR :one
-- A new QR for the same charge (the provider made one; the payment of an earlier QR is still credited once).
update payment_intents set qr_payload = @qr_payload, qr_expires_at = sqlc.narg('qr_expires_at'), updated_at = now()
where business_id = @business_id and id = @id and status = 'pending' and provider_ref is not null
returning *;

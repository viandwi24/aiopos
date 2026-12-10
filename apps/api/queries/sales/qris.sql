-- QRIS payments in a pushed sale (CORE-17): the payment names the intent the server saw paid.

-- name: ClaimQRISIntent :one
-- Use a captured intent for one payment of the order it was made for, on the outlet it was made at: the amount must be what the provider took, the intent must
-- not be used by another payment nor settled as an orphan by the owner. Claiming again for the same
-- payment (a resend) succeeds. No row: the caller asks GetQRISIntent why.
update payment_intents i set payment_id = @payment_id, updated_at = now()
where i.business_id = @business_id and i.id = @id and i.status = 'captured'
  and i.order_id = @order_id and i.outlet_id = @outlet_id
  and i.captured_amount = @amount and (i.payment_id is null or i.payment_id = @payment_id)
  and not exists (
      select 1 from payment_orphan_resolutions r where r.business_id = i.business_id and r.intent_id = i.id)
returning i.provider_code, i.provider_ref;

-- name: GetQRISIntent :one
select i.status, i.captured_amount, i.payment_id, i.method_code, i.order_id, i.outlet_id,
       exists (select 1 from payment_orphan_resolutions r where r.business_id = i.business_id and r.intent_id = i.id) as resolved
from payment_intents i
where i.business_id = @business_id and i.id = @id;

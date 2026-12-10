-- Void (CORE-23) and refund (CORE-24) from a device's push (docs/specs/sales.md). Runs in the
-- transaction of one business (tenant.Tx through core/sync); every statement names the business.

-- name: LockOrderForChange :one
-- The order a void or refund acts on, locked until the transaction ends so two devices cannot
-- refund the same money twice.
select id, outlet_id, status, order_type, total, paid_total, refunded_total,
       tax_rate_bp, tax_inclusive, tax_includes_service, service_charge_bp, rounding_mode, rounding_unit,
       service_charge_total, tax_total, fee_total, charges, rounding
from orders
where business_id = @business_id and id = @id
for update;

-- name: ListOrderLinesForChange :many
-- Every line of the order with what was refunded of it so far.
select l.id, l.status, l.qty, (l.qty * 1000)::bigint as qty_milli, l.unit_price, l.modifiers_total, l.net, l.tax_exempt, l.fee_flag,
       coalesce((select sum(rl.qty * 1000) from refund_lines rl
                 where rl.business_id = l.business_id and rl.order_line_id = l.id), 0)::bigint as refunded_qty_milli,
       coalesce((select sum(rl.amount) from refund_lines rl
                 where rl.business_id = l.business_id and rl.order_line_id = l.id), 0)::bigint as refunded_amount
from order_lines l
where l.business_id = @business_id and l.order_id = @order_id
order by l.created_at, l.id;

-- name: ListOrderDiscountsForChange :many
select id, order_line_id, kind, value
from order_discounts
where business_id = @business_id and order_id = @order_id;

-- name: VoidOrder :execrows
update orders
set status = 'voided', voided_by = @voided_by, void_approved_by = @void_approved_by, void_reason = @void_reason,
    void_reason_note = @void_reason_note, voided_at = @voided_at, version = version + 1
where business_id = @business_id and id = @id and status = 'open';

-- name: VoidOrderLines :execrows
update order_lines
set status = 'voided', voided_by = @voided_by, void_approved_by = @void_approved_by, void_reason = @void_reason,
    void_reason_note = @void_reason_note, voided_at = @voided_at
where business_id = @business_id and order_id = @order_id and status = 'active'
  and (sqlc.narg(ids)::uuid[] is null or id = any(sqlc.narg(ids)::uuid[]));

-- name: SetOpenLineAmounts :exec
-- An open bill's line after a void elsewhere in it: the order discount is shared again.
update order_lines
set gross = @gross, line_discount = @line_discount, order_discount_alloc = @order_discount_alloc, net = @net
where business_id = @business_id and id = @id and status = 'active';

-- name: SetOpenOrderTotals :exec
update orders
set subtotal = @subtotal, discount_total = @discount_total, service_charge_total = @service_charge_total,
    tax_total = @tax_total, fee_total = @fee_total, charges = @charges, rounding = @rounding, total = @total, version = version + 1
where business_id = @business_id and id = @id and status = 'open';

-- name: GetRefund :one
select id, order_id from refunds where business_id = @business_id and id = @id;

-- name: RefundTotalsOfOrder :one
select coalesce(sum(service_charge), 0)::bigint as service_charge, coalesce(sum(tax), 0)::bigint as tax
from refunds
where business_id = @business_id and order_id = @order_id;

-- name: RefundChargesOfOrder :many
-- What earlier refunds gave back per tax and per fee (PAR-16), oldest first.
select charges from refunds
where business_id = @business_id and order_id = @order_id
order by created_at, id;

-- name: GetShiftOfDevice :one
select id, status from shifts where business_id = @business_id and id = @id and device_id = @device_id;

-- name: InsertRefund :execrows
insert into refunds (
    id, business_id, outlet_id, device_id, shift_id, order_id, reason_code, reason_note, restock, total,
    lines_amount, service_charge, tax, fee_total, charges, rounding, created_by, approved_by, approval_id, created_at, ext)
values (
    @id, @business_id, @outlet_id, @device_id, @shift_id, @order_id, @reason_code, @reason_note, @restock, @total,
    @lines_amount, @service_charge, @tax, @fee_total, @charges, @rounding, @created_by, @approved_by, @approval_id, @created_at, @ext)
on conflict do nothing;

-- name: InsertRefundLine :execrows
insert into refund_lines (id, business_id, refund_id, order_line_id, qty, amount, tax_amount)
values (@id, @business_id, @refund_id, @order_line_id, @qty, @amount, @tax_amount)
on conflict do nothing;

-- name: InsertRefundPayment :execrows
insert into refund_payments (id, business_id, refund_id, method_code, amount, manual, reference, created_at)
values (@id, @business_id, @refund_id, @method_code, @amount, true, @reference, @created_at)
on conflict do nothing;

-- name: AddRefundToOrder :execrows
-- The order's running refund total and status (paid -> partially_refunded -> refunded).
update orders
set refunded_total = refunded_total + @amount, status = @status, version = version + 1
where business_id = @business_id and id = @id and status in ('paid', 'partially_refunded');

-- name: InsertSalesAudit :exec
insert into audit_log (business_id, actor_membership_id, approved_by, device_id, action, target_type, target_id, data)
values (@business_id, @actor_membership_id, @approved_by, @device_id, @action, @target_type, @target_id, @data);

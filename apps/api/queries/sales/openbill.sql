-- Open bills (CORE-14), split bill (CORE-15) and partial payments from a device's push
-- (docs/specs/sales.md). Runs in the transaction of one business; every statement names the business.
-- change_log for entity open_order is written by the trigger orders_open_change_log (migration 0015).

-- name: LockOpenOrder :one
-- An order an open-bill mutation acts on, locked until the transaction ends: two devices changing
-- the same bill are applied one after the other.
select id, outlet_id, device_id, shift_id, number, status, label, label_at, order_type, channel,
       parent_order_id, tax_rate_bp, tax_inclusive, tax_includes_service, service_charge_bp,
       rounding_mode, rounding_unit, rounding_adjust, subtotal, total, paid_total, created_by,
       created_at, ext
from orders
where business_id = @business_id and id = @id
for update;

-- name: ListOpenOrderLines :many
-- Every line of an order, in the order they were added.
select id, variant_id, product_name, variant_name, category_id, (qty * 1000)::bigint as qty_milli,
       unit_price, modifiers, modifiers_total, tax_exempt, fee_flag, note, status, qty_at, note_at, created_by,
       created_at
from order_lines
where business_id = @business_id and order_id = @order_id
order by created_at, id;

-- name: GetLineOrder :one
-- Which order a line id belongs to, if any.
select order_id from order_lines where business_id = @business_id and id = @id;

-- name: InsertOpenOrder :execrows
insert into orders (
    id, business_id, outlet_id, device_id, shift_id, number, channel, order_type, label, label_at,
    customer_id, parent_order_id, status, tax_rate_bp, tax_inclusive, tax_includes_service,
    service_charge_bp, rounding_mode, rounding_unit, rounding_adjust, created_by, created_at, ext)
values (
    @id, @business_id, @outlet_id, @device_id, @shift_id, @number, @channel, @order_type, @label, @label_at,
    @customer_id, @parent_order_id, 'open', @tax_rate_bp, @tax_inclusive, @tax_includes_service,
    @service_charge_bp, @rounding_mode, @rounding_unit, @rounding_adjust, @created_by, @created_at, @ext)
on conflict do nothing;

-- name: InsertOpenLine :execrows
-- A line of an open bill. Amounts are set right after by SetOpenLineMoney.
insert into order_lines (
    id, business_id, order_id, variant_id, product_name, variant_name, category_id, qty, unit_price,
    modifiers, modifiers_total, gross, net, tax_exempt, fee_flag, note, created_by, created_at, qty_at, note_at, ext)
values (
    @id, @business_id, @order_id, @variant_id, @product_name, @variant_name, @category_id, @qty, @unit_price,
    @modifiers, @modifiers_total, 0, 0, @tax_exempt, @fee_flag, @note, @created_by, @created_at, @created_at, @created_at, @ext)
on conflict do nothing;

-- name: SetOpenLineQty :exec
update order_lines set qty = @qty, qty_at = @qty_at
where business_id = @business_id and id = @id and status = 'active';

-- name: SetOpenLineNote :exec
update order_lines set note = @note, note_at = @note_at
where business_id = @business_id and id = @id and status = 'active';

-- name: SetOpenLineMoney :exec
update order_lines
set gross = @gross, line_discount = 0, order_discount_alloc = 0, net = @net
where business_id = @business_id and id = @id and status = 'active';

-- name: MoveOpenLine :exec
-- A line that came after the bill was paid or split moves to the bill that carries it over.
update order_lines set order_id = @to_order_id
where business_id = @business_id and id = @id and order_id = @from_order_id;

-- name: SetOpenLabel :exec
update orders set label = @label, label_at = @label_at
where business_id = @business_id and id = @id and status = 'open';

-- name: SetOpenTotals :exec
-- The totals of an open bill after its lines changed, recomputed by core/sales/money.
update orders
set subtotal = @subtotal, discount_total = 0, service_charge_total = @service_charge_total,
    tax_total = @tax_total, fee_total = @fee_total, charges = @charges, rounding = @rounding, total = @total, version = version + 1
where business_id = @business_id and id = @id and status = 'open';

-- name: CloseOpenOrder :execrows
-- An open bill paid by order.complete: the totals and lines become what was paid.
update orders
set status = 'paid', shift_id = coalesce(shift_id, @shift_id), order_type = @order_type,
    subtotal = @subtotal, discount_total = @discount_total, service_charge_total = @service_charge_total,
    tax_total = @tax_total, fee_total = @fee_total, charges = @charges, rounding = @rounding, total = @total, paid_total = @paid_total,
    total_mismatch = @total_mismatch, closed_by = @closed_by, closed_at = @closed_at,
    ext = ext || @ext::jsonb, version = version + 1
where business_id = @business_id and id = @id and status = 'open';

-- name: SetPaidLine :exec
-- A line of an open bill as it was paid (order.complete): quantity and the server's amounts. The
-- payer's view wins (docs/specs/sales.md, open bills rule 5): a line voided on another tablet
-- meanwhile was paid, so it is active again. The overruled void moves to ext.void_overruled (it also
-- stays in the audit log), and the order is flagged open_bill_changed.
update order_lines
set qty = @qty, unit_price = @unit_price, modifiers = @modifiers, modifiers_total = @modifiers_total,
    gross = @gross, line_discount = @line_discount, order_discount_alloc = @order_discount_alloc, net = @net,
    tax_exempt = @tax_exempt, fee_flag = @fee_flag, note = @note, cost_snapshot = @cost_snapshot,
    status = 'active',
    ext = case when status = 'voided' then ext || jsonb_build_object('void_overruled', jsonb_build_object(
              'voided_by', voided_by, 'void_approved_by', void_approved_by, 'void_reason', void_reason,
              'void_reason_note', void_reason_note, 'voided_at', voided_at)) else ext end,
    voided_by = null, void_approved_by = null, void_reason = null, void_reason_note = null, voided_at = null
where business_id = @business_id and id = @id and order_id = @order_id;

-- name: MarkOrderSplit :execrows
update orders set status = 'split', closed_by = @closed_by, closed_at = @closed_at,
    ext = ext || @ext::jsonb, version = version + 1
where business_id = @business_id and id = @id and status = 'open';

-- name: AddOrderPayment :exec
-- Money taken on an order outside order.complete (a part paid, or a payment after it was closed).
update orders set paid_total = paid_total + @amount, ext = ext || @ext::jsonb, version = version + 1
where business_id = @business_id and id = @id;

-- name: SumOrderPayments :one
select coalesce(sum(amount), 0)::bigint from payments
where business_id = @business_id and order_id = @order_id and status = 'captured';

-- name: GetPaymentOwner :one
select order_id from payments where business_id = @business_id and id = @id;

-- name: InsertLineChange :exec
insert into order_line_changes (
    id, business_id, order_id, order_line_id, kind, qty_before, qty_after, note, reason, outcome,
    actor_id, device_id, mutation_id, created_at)
values (
    @id, @business_id, @order_id, @order_line_id, @kind, @qty_before, @qty_after, @note, @reason, @outcome,
    @actor_id, @device_id, @mutation_id, @created_at)
on conflict do nothing;

-- name: ReadOpenOrders :many
-- The open bills of an outlet among the ids (sync Reader), with the device holding each, if any.
select o.id, o.number, o.label, o.order_type, o.channel, o.customer_id, o.device_id, o.parent_order_id,
       o.tax_rate_bp, o.tax_inclusive, o.tax_includes_service, o.service_charge_bp, o.rounding_mode,
       o.rounding_unit, o.rounding_adjust, o.subtotal, o.service_charge_total, o.tax_total, o.fee_total, o.rounding,
       o.total, o.paid_total, o.version, o.created_by, o.created_at, o.ext,
       c.device_id as claim_device_id, cd.code as claim_device_code, c.expires_at as claim_expires_at
from orders o
left join open_order_claims c on c.business_id = o.business_id and c.order_id = o.id and c.expires_at > now()
left join devices cd on cd.business_id = c.business_id and cd.id = c.device_id
where o.business_id = @business_id and o.outlet_id = @outlet_id and o.status = 'open'
  and o.id = any(@ids::uuid[]);

-- name: SnapshotOpenOrderIDs :many
select id from orders
where business_id = @business_id and outlet_id = @outlet_id and status = 'open' and id > @after
order by id
limit @lim;

-- name: ListLinesOfOrders :many
select id, order_id, variant_id, product_name, variant_name, category_id, qty::text as qty, unit_price,
       modifiers, modifiers_total, gross, net, tax_exempt, fee_flag, note, status, created_by, created_at
from order_lines
where business_id = @business_id and order_id = any(@order_ids::uuid[])
order by created_at, id;

-- name: ListPaymentsOfOrders :many
select id, order_id, method_code, amount, shift_id, created_at
from payments
where business_id = @business_id and order_id = any(@order_ids::uuid[]) and status = 'captured'
order by created_at, id;

-- name: ClaimOpenOrder :one
-- Take or renew the hold of an open bill: granted when nobody holds it, the hold has expired, or
-- this device already holds it. Returns the hold as it is after the call.
insert into open_order_claims (business_id, order_id, outlet_id, device_id, claimed_at, expires_at)
values (@business_id, @order_id, @outlet_id, @device_id, now(), now() + make_interval(secs => @ttl_seconds::float8))
on conflict (business_id, order_id) do update
set device_id = excluded.device_id,
    claimed_at = case when open_order_claims.device_id = excluded.device_id
                      then open_order_claims.claimed_at else excluded.claimed_at end,
    expires_at = excluded.expires_at
where open_order_claims.device_id = excluded.device_id or open_order_claims.expires_at <= now()
returning device_id, claimed_at, expires_at;

-- name: GetOpenOrderClaim :one
select c.device_id, d.code as device_code, c.claimed_at, c.expires_at
from open_order_claims c
join devices d on d.business_id = c.business_id and d.id = c.device_id
where c.business_id = @business_id and c.order_id = @order_id;

-- name: ReleaseOpenOrderClaim :execrows
delete from open_order_claims
where business_id = @business_id and order_id = @order_id and (sqlc.narg(device_id)::uuid is null or device_id = sqlc.narg(device_id)::uuid);

-- name: GetOpenOrderOutlet :one
select outlet_id, status from orders where business_id = @business_id and id = @id;

-- name: LogOpenOrderClaim :exec
-- A hold taken or released changes what the other tablets show ("sedang dibuka di K1").
insert into change_log (business_id, outlet_id, entity, entity_id, op)
values (@business_id, @outlet_id, 'open_order', @order_id, 'upsert');

-- name: GetDeviceCode :one
select code from devices where business_id = @business_id and id = @id;

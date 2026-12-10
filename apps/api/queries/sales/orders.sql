-- Sales applied from a device's push (docs/specs/sales.md, offline-sync.md section 3).
-- Everything runs in the transaction of one business (tenant.Tx through core/sync), and every
-- statement still names the business: it is the leading column of every index used here.

-- name: GetMember :one
-- The member a mutation says acted, and whether they may work in the outlet of the device.
select m.id, m.role, m.status, m.permissions_add, m.permissions_remove, m.discount_limit_bp,
       (m.all_outlets or exists (
            select 1 from membership_outlets mo
            where mo.membership_id = m.id and mo.outlet_id = @outlet_id)) as outlet_ok
from memberships m
where m.business_id = @business_id and m.id = @id;

-- name: GetDeviceCodes :one
-- The codes a receipt number must start with: {outlet}-{device}-.
select o.code as outlet_code, d.code as device_code
from devices d
join outlets o on o.business_id = d.business_id and o.id = d.outlet_id
where d.business_id = @business_id and d.id = @device_id;

-- name: GetServiceOrderTypes :one
select service_order_types from business_settings where business_id = @business_id;

-- name: ListVariantCosts :many
-- Existing variants among the ids, with the cost price to snapshot on the line.
select id, cost
from product_variants
where business_id = @business_id and id = any(@ids::uuid[]);

-- name: ListVariantFeeFlags :many
-- The product fee flag of each variant, as the catalog has it now (the till's copy is checked against it).
select v.id, p.fee_flag
from product_variants v
join products p on p.business_id = v.business_id and p.id = v.product_id
where v.business_id = @business_id and v.id = any(@ids::uuid[]);

-- name: GetOpenShiftOfDevice :one
-- A shift of this device; the sale links to it when the server already knows it.
select id from shifts where business_id = @business_id and id = @id and device_id = @device_id;

-- name: GetOrder :one
select id, number, total, paid_total, status
from orders
where business_id = @business_id and id = @id;

-- name: GetOrderIDByNumber :one
select id from orders where business_id = @business_id and number = @number;

-- name: InsertOrder :execrows
-- Any unique clash (the id, or (business, id), or the receipt number) inserts nothing: zero rows.
insert into orders (
    id, business_id, outlet_id, device_id, shift_id, number, channel, order_type, label, status,
    tax_rate_bp, tax_inclusive, tax_includes_service, service_charge_bp, rounding_mode, rounding_unit,
    subtotal, discount_total, service_charge_total, tax_total, fee_total, charges, rounding, total, paid_total,
    total_mismatch, created_by, created_at, closed_by, closed_at, ext, customer_id)
values (
    @id, @business_id, @outlet_id, @device_id, @shift_id, @number, @channel, @order_type, @label, 'paid',
    @tax_rate_bp, @tax_inclusive, @tax_includes_service, @service_charge_bp, @rounding_mode, @rounding_unit,
    @subtotal, @discount_total, @service_charge_total, @tax_total, @fee_total, @charges, @rounding, @total, @paid_total,
    @total_mismatch, @created_by, @created_at, @closed_by, @closed_at, @ext, sqlc.narg(customer_id))
on conflict do nothing;

-- name: SetOrderCustomer :exec
-- The customer of an open bill being paid (CORE-30), when it has none yet.
update orders set customer_id = @customer_id
where business_id = @business_id and id = @id and customer_id is null;

-- name: InsertOrderLine :execrows
insert into order_lines (
    id, business_id, order_id, variant_id, product_name, variant_name, category_id, qty, unit_price,
    modifiers, modifiers_total, gross, line_discount, order_discount_alloc, net, tax_alloc, tax_exempt, fee_flag,
    cost_snapshot, note, created_by, created_at)
values (
    @id, @business_id, @order_id, @variant_id, @product_name, @variant_name, @category_id, @qty, @unit_price,
    @modifiers, @modifiers_total, @gross, @line_discount, @order_discount_alloc, @net, @tax_alloc, @tax_exempt, @fee_flag,
    @cost_snapshot, @note, @created_by, @created_at)
on conflict do nothing;

-- name: InsertPayment :execrows
insert into payments (
    id, business_id, outlet_id, device_id, shift_id, order_id, method_code, amount, tendered, change_due,
    reference, created_by, created_at, intent_id, provider_code)
values (
    @id, @business_id, @outlet_id, @device_id, @shift_id, @order_id, @method_code, @amount, @tendered, @change_due,
    @reference, @created_by, @created_at, sqlc.narg('intent_id'), sqlc.narg('provider_code'))
on conflict do nothing;

-- name: ListPaymentMethodsByCode :many
-- The business's methods among the codes a sale was paid with (CORE-18): kind and whether enabled.
select code, kind, enabled
from payment_methods
where business_id = @business_id and code = any(@codes::text[]);

-- name: InsertOrderDiscount :execrows
-- One discount of a pushed sale (CORE-12), with the amount the server computed.
insert into order_discounts (
    id, business_id, order_id, order_line_id, kind, value, amount, reason, created_by, approved_by,
    approval_id, created_at)
values (
    @id, @business_id, @order_id, @order_line_id, @kind, @value, @amount, @reason, @created_by, @approved_by,
    @approval_id, @created_at)
on conflict do nothing;

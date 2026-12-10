-- Stock ledger (CORE-28, docs/specs/stock.md, ADR-0008). Always inside tenant.Tx.
-- Quantities travel as text so no float ever touches them (numeric(14,3) in the database).

-- name: InsertMovement :one
-- Writes one movement. Nothing is written (no row) when the movement exists already: same id, or
-- the same source line for the same reason (stock_movements_source_line), or the same count and
-- variant for an opname (stock_movements_count_variant).
insert into stock_movements (id, business_id, outlet_id, variant_id, qty_delta, reason, adjust_reason,
    ref_type, ref_id, ref_line_id, note, created_by, device_id, created_at)
values (@id, @business_id, @outlet_id, @variant_id, (sqlc.arg('qty')::text)::numeric, @reason, sqlc.narg('adjust_reason'),
    sqlc.narg('ref_type'), sqlc.narg('ref_id'), sqlc.narg('ref_line_id'), sqlc.narg('note'),
    sqlc.narg('created_by'), sqlc.narg('device_id'), @created_at)
on conflict do nothing
returning id;

-- name: ApplyBalance :one
-- Adds a movement to the balance of its outlet and variant and says whether this movement took the
-- balance to or below the variant's minimum, or below zero (the thresholds crossed now, not before).
with b as (
    insert into stock_balances (business_id, outlet_id, variant_id, on_hand)
    values (@business_id, @outlet_id, @variant_id, (sqlc.arg('qty')::text)::numeric)
    on conflict (business_id, outlet_id, variant_id)
    do update set on_hand = stock_balances.on_hand + excluded.on_hand, updated_at = now()
    returning on_hand
)
select b.on_hand::text as on_hand,
       coalesce(v.min_stock::text, '')::text as min_stock,
       (v.min_stock is not null and b.on_hand <= v.min_stock and b.on_hand - (sqlc.arg('qty')::text)::numeric > v.min_stock)::boolean as crossed_min,
       (b.on_hand < 0 and b.on_hand - (sqlc.arg('qty')::text)::numeric >= 0)::boolean as went_negative
from b
join product_variants v on v.business_id = @business_id and v.id = @variant_id;

-- name: GetMovement :one
select id, outlet_id, variant_id, qty_delta::text as qty_delta, reason
from stock_movements
where business_id = @business_id and id = @id;

-- name: VariantForStock :one
select v.id, v.product_id, p.name as product_name, v.name as variant_name, v.sku, p.track_stock,
       (v.archived_at is not null or p.archived_at is not null)::boolean as archived
from product_variants v
join products p on p.business_id = v.business_id and p.id = v.product_id
where v.business_id = @business_id and v.id = @id;

-- name: OutletIsActive :one
select exists (select 1 from outlets where business_id = @business_id and id = @id and archived_at is null);

-- name: GetMember :one
-- The member a device mutation says acted, and whether they may work in the outlet of the device.
select m.id, m.role, m.status, m.permissions_add, m.permissions_remove,
       (m.all_outlets or exists (
            select 1 from membership_outlets mo
            where mo.membership_id = m.id and mo.outlet_id = @outlet_id)) as outlet_ok
from memberships m
where m.business_id = @business_id and m.id = @id;

-- name: InsertStockAudit :exec
insert into audit_log (business_id, actor_membership_id, actor_user_id, approved_by, device_id, action, target_type, target_id, data)
values (@business_id, @actor_membership_id, @actor_user_id, @approved_by, @device_id, @action, @target_type, @target_id, @data);

-- name: SetMinStock :execrows
-- The warning level of a variant (CORE-28 rule 4); null switches the warning off.
update product_variants set min_stock = (sqlc.narg('min_stock')::text)::numeric
where business_id = @business_id and id = @id;

-- Sources: what a sale, a void and a refund move (events from core/sales).

-- name: OrderForStock :one
select id, outlet_id, status from orders where business_id = @business_id and id = @id;

-- name: SaleLines :many
-- The lines a paid order takes from stock: active lines of variants whose product is tracked.
select l.id, l.variant_id, l.qty::text as qty
from order_lines l
join product_variants v on v.business_id = l.business_id and v.id = l.variant_id
join products p on p.business_id = v.business_id and p.id = v.product_id
where l.business_id = @business_id and l.order_id = @order_id and l.status = 'active' and p.track_stock
order by l.created_at, l.id;

-- name: VoidedLinesWithSale :many
-- Voided lines of an order that had taken stock: each gives its sale back once.
select l.id, s.variant_id, s.outlet_id, (-s.qty_delta)::text as qty
from order_lines l
join stock_movements s on s.business_id = l.business_id and s.reason = 'sale' and s.ref_line_id = l.id
where l.business_id = @business_id and l.order_id = @order_id and l.status = 'voided'
order by l.created_at, l.id;

-- name: RefundForStock :one
select id, outlet_id, order_id, restock from refunds where business_id = @business_id and id = @id;

-- name: RefundLinesWithSale :many
-- Refunded lines whose order line had taken stock; a line that never took stock gives nothing back.
select rl.id, s.variant_id, s.outlet_id, rl.qty::text as qty
from refund_lines rl
join stock_movements s on s.business_id = rl.business_id and s.reason = 'sale' and s.ref_line_id = rl.order_line_id
where rl.business_id = @business_id and rl.refund_id = @refund_id
order by rl.id;

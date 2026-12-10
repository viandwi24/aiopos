-- Transaction history for the admin (US-102, CORE-34). Read only, inside a tenant read transaction.

-- name: ListOrders :many
-- Newest first by created_at, then id. outlet_ids null: every outlet; empty: none. member_id: only
-- the orders of shifts this person opened or closed (report.view_own_shift). Search: number
-- (contains, case-insensitive), customer (name contains), customer_id (exact), total (exact rupiah). after_id: the last
-- row of the previous page.
select o.id, o.number, o.outlet_id, ol.name as outlet_name, o.device_id, d.code as device_code, o.shift_id,
       o.status, o.order_type, o.label, o.customer_id, c.name as customer_name,
       o.total, o.paid_total, o.refunded_total, o.total_mismatch,
       o.created_by, cb.display_name as created_by_name, o.created_at, o.closed_at,
       (select count(*) from order_lines l where l.business_id = o.business_id and l.order_id = o.id and l.status = 'active')::bigint as line_count
from orders o
join outlets ol on ol.business_id = o.business_id and ol.id = o.outlet_id
join devices d on d.business_id = o.business_id and d.id = o.device_id
join memberships cb on cb.business_id = o.business_id and cb.id = o.created_by
left join customers c on c.business_id = o.business_id and c.id = o.customer_id
where o.business_id = @business_id
  and (sqlc.narg(outlet_ids)::uuid[] is null or o.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
  and (sqlc.narg(status)::text is null or o.status = sqlc.narg(status)::text)
  and (sqlc.narg(shift_id)::uuid is null or o.shift_id = sqlc.narg(shift_id)::uuid)
  and (sqlc.narg(device_id)::uuid is null or o.device_id = sqlc.narg(device_id)::uuid)
  and (sqlc.narg(created_by)::uuid is null or o.created_by = sqlc.narg(created_by)::uuid)
  and (sqlc.narg(member_id)::uuid is null or exists (
        select 1 from shifts s where s.business_id = o.business_id and s.id = o.shift_id
          and (s.opened_by = sqlc.narg(member_id)::uuid or s.closed_by = sqlc.narg(member_id)::uuid)))
  and (sqlc.narg(number)::text is null or o.number ilike '%' || sqlc.narg(number)::text || '%')
  and (sqlc.narg(customer)::text is null or c.name ilike '%' || sqlc.narg(customer)::text || '%')
  and (sqlc.narg(customer_id)::uuid is null or o.customer_id = sqlc.narg(customer_id)::uuid)
  and (sqlc.narg(total)::bigint is null or o.total = sqlc.narg(total)::bigint)
  and (sqlc.narg(from_ts)::timestamptz is null or o.created_at >= sqlc.narg(from_ts)::timestamptz)
  and (sqlc.narg(to_ts)::timestamptz is null or o.created_at < sqlc.narg(to_ts)::timestamptz)
  and (sqlc.narg(after_id)::uuid is null or (o.created_at, o.id) < (
        select a.created_at, a.id from orders a where a.business_id = @business_id and a.id = sqlc.narg(after_id)::uuid))
order by o.created_at desc, o.id desc
limit @lim;

-- name: GetOrder :one
select o.id, o.number, o.outlet_id, ol.name as outlet_name, o.device_id, d.code as device_code, d.name as device_name,
       o.shift_id, o.status, o.channel, o.order_type, o.label, o.customer_id, c.name as customer_name,
       o.tax_rate_bp, o.tax_inclusive, o.service_charge_bp,
       o.subtotal, o.discount_total, o.service_charge_total, o.tax_total, o.rounding, o.total,
       o.paid_total, o.refunded_total, o.total_mismatch,
       o.created_by, cb.display_name as created_by_name, o.created_at,
       o.closed_by, clb.display_name as closed_by_name, o.closed_at,
       o.voided_by, vb.display_name as voided_by_name, o.void_approved_by, vab.display_name as void_approved_by_name,
       o.void_reason, o.void_reason_note, o.voided_at,
       (s.opened_by is not distinct from sqlc.narg(member_id)::uuid or s.closed_by is not distinct from sqlc.narg(member_id)::uuid)::boolean as own_shift
from orders o
join outlets ol on ol.business_id = o.business_id and ol.id = o.outlet_id
join devices d on d.business_id = o.business_id and d.id = o.device_id
join memberships cb on cb.business_id = o.business_id and cb.id = o.created_by
left join memberships clb on clb.business_id = o.business_id and clb.id = o.closed_by
left join memberships vb on vb.business_id = o.business_id and vb.id = o.voided_by
left join memberships vab on vab.business_id = o.business_id and vab.id = o.void_approved_by
left join customers c on c.business_id = o.business_id and c.id = o.customer_id
left join shifts s on s.business_id = o.business_id and s.id = o.shift_id
where o.business_id = @business_id and o.id = @id;

-- name: ListOrderLines :many
select l.id, l.product_name, l.variant_name, l.qty::text as qty, l.unit_price, l.modifiers, l.modifiers_total,
       l.gross, l.line_discount, l.order_discount_alloc, l.net, l.tax_alloc, l.note, l.status,
       l.voided_by, vb.display_name as voided_by_name, l.void_approved_by, vab.display_name as void_approved_by_name,
       l.void_reason, l.void_reason_note, l.voided_at, l.created_at
from order_lines l
left join memberships vb on vb.business_id = l.business_id and vb.id = l.voided_by
left join memberships vab on vab.business_id = l.business_id and vab.id = l.void_approved_by
where l.business_id = @business_id and l.order_id = @order_id
order by l.created_at, l.id;

-- name: ListOrderDiscounts :many
select x.id, x.order_line_id, x.kind, x.value, x.amount, x.reason, x.created_by, cb.display_name as created_by_name,
       x.approved_by, ab.display_name as approved_by_name, x.created_at
from order_discounts x
join memberships cb on cb.business_id = x.business_id and cb.id = x.created_by
left join memberships ab on ab.business_id = x.business_id and ab.id = x.approved_by
where x.business_id = @business_id and x.order_id = @order_id
order by x.created_at, x.id;

-- name: ListOrderPayments :many
select p.id, p.method_code, p.status, p.amount, p.tendered, p.change_due, p.reference, p.shift_id,
       p.created_by, cb.display_name as created_by_name, p.created_at
from payments p
left join memberships cb on cb.business_id = p.business_id and cb.id = p.created_by
where p.business_id = @business_id and p.order_id = @order_id
order by p.created_at, p.id;

-- name: ListOrderRefunds :many
select r.id, r.reason_code, r.reason_note, r.restock, r.total, r.lines_amount, r.service_charge, r.tax, r.rounding, r.shift_id,
       r.created_by, cb.display_name as created_by_name, r.approved_by, ab.display_name as approved_by_name, r.created_at,
       coalesce((select jsonb_agg(jsonb_build_object('method_code', rp.method_code, 'amount', rp.amount, 'manual', rp.manual,
                                                     'reference', rp.reference) order by rp.id)
                 from refund_payments rp where rp.business_id = r.business_id and rp.refund_id = r.id), '[]')::jsonb as payments,
       coalesce((select jsonb_agg(jsonb_build_object('order_line_id', rl.order_line_id, 'qty', rl.qty::text, 'amount', rl.amount,
                                                     'tax_amount', rl.tax_amount) order by rl.id)
                 from refund_lines rl where rl.business_id = r.business_id and rl.refund_id = r.id), '[]')::jsonb as lines
from refunds r
join memberships cb on cb.business_id = r.business_id and cb.id = r.created_by
join memberships ab on ab.business_id = r.business_id and ab.id = r.approved_by
where r.business_id = @business_id and r.order_id = @order_id
order by r.created_at, r.id;

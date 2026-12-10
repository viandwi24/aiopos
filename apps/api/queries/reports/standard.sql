-- The five standard reports (CORE-31) and the owner's phone summary (CORE-32). Read only, inside a
-- tenant read transaction: row level security decides the business; business_id is still named so
-- the indexes lead with it. Every report counts the same orders as SalesTotals (sales.sql): status
-- paid, partially_refunded or refunded, closed_at in [from_ts, to_ts), at the outlets asked
-- (outlet_ids null = every outlet, empty = none). Refunds count on the day of the refund at the outlet
-- that refunded. Keep these filters equal to SalesTotals: the reports must reconcile.

-- name: ProductSales :many
-- One row per variant and category as sold. Sold lines and refunded lines of the range are put
-- together, then summed. tax_inside is the tax inside the price of an order in "price includes tax"
-- mode, split over its active lines by their net value (tax-exempt lines take none unless every line
-- is exempt), cumulatively so the shares add up to the order's tax_total exactly. It is attribution
-- for the report, not order math: orders.tax_total stays the figure.
with picked as (
    select o.id, o.tax_inclusive, o.tax_total
    from orders o
    where o.business_id = @business_id
      and o.status in ('paid', 'partially_refunded', 'refunded')
      and o.closed_at >= @from_ts and o.closed_at < @to_ts
      and (sqlc.narg(outlet_ids)::uuid[] is null or o.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
), sold as (
    select l.id, l.order_id, l.variant_id, l.category_id, l.qty, l.gross,
           l.line_discount + l.order_discount_alloc as discount, l.net, l.cost_snapshot,
           p.tax_inclusive, p.tax_total,
           case when bool_and(l.tax_exempt) over (partition by l.order_id) then l.net
                when l.tax_exempt then 0 else l.net end as w
    from order_lines l
    join picked p on p.id = l.order_id
    where l.business_id = @business_id and l.status = 'active'
), cum as (
    select sold.*,
           sum(w) over (partition by order_id order by id rows between unbounded preceding and current row) as cw,
           sum(w) over (partition by order_id) as tw,
           row_number() over (partition by order_id order by id) as rn
    from sold
), lines as (
    select variant_id, category_id, qty, 0::numeric as refunded_qty, gross, discount, 0::bigint as refunded,
           case when not tax_inclusive then 0
                when tw > 0 then tax_total * cw / tw - tax_total * (cw - w) / tw
                when rn = 1 then tax_total
                else 0 end as tax_inside,
           net as value, cost_snapshot,
           case when cost_snapshot is null then 0 else round(cost_snapshot * qty) end as cost,
           case when cost_snapshot is null then 1 else 0 end as no_cost
    from cum
    union all
    select ol.variant_id, ol.category_id, 0, rl.qty, 0, 0,
           rl.amount - case when o.tax_inclusive then rl.tax_amount else 0 end,
           0, 0, ol.cost_snapshot,
           case when ol.cost_snapshot is null then 0 else round(ol.cost_snapshot * rl.qty) end,
           0
    from refund_lines rl
    join refunds r on r.business_id = rl.business_id and r.id = rl.refund_id
    join order_lines ol on ol.business_id = rl.business_id and ol.id = rl.order_line_id
    join orders o on o.business_id = r.business_id and o.id = r.order_id
    where rl.business_id = @business_id
      and r.created_at >= @from_ts and r.created_at < @to_ts
      and (sqlc.narg(outlet_ids)::uuid[] is null or r.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
), grouped as (
    select variant_id, category_id,
           sum(qty)          as qty,
           sum(refunded_qty) as refunded_qty,
           sum(gross)        as gross,
           sum(discount)     as discount,
           sum(refunded)     as refunded,
           sum(tax_inside)   as tax_inside,
           -- profit: value without the tax inside, minus cost, of lines with a cost; a refund takes both back
           coalesce(sum(case when cost_snapshot is null then 0 else value - tax_inside - cost end) filter (where refunded_qty = 0), 0)
             - coalesce(sum(case when cost_snapshot is null then 0 else refunded - cost end) filter (where refunded_qty > 0), 0) as profit_raw,
           bool_or(cost_snapshot is not null) as has_cost,
           sum(no_cost)      as no_cost
    from lines
    group by variant_id, category_id
)
select g.variant_id, v.product_id, p.name as product_name, v.name as variant_name, v.sku,
       g.category_id, coalesce(c.name, '')::text as category_name,
       g.qty::text as qty, g.refunded_qty::text as refunded_qty,
       g.gross::bigint as gross_sales, g.discount::bigint as discounts, g.refunded::bigint as refunds,
       g.tax_inside::bigint as tax_inside_price,
       coalesce(g.profit_raw, 0)::bigint as gross_profit, g.has_cost::boolean as has_cost,
       g.no_cost::bigint as lines_without_cost
from grouped g
join product_variants v on v.business_id = @business_id and v.id = g.variant_id
join products p on p.business_id = v.business_id and p.id = v.product_id
left join categories c on c.business_id = @business_id and c.id = g.category_id
order by (g.gross - g.discount - g.refunded - g.tax_inside) desc, p.name, v.name, g.variant_id;

-- name: PaymentMethodTotals :many
-- Per method: captured payments of the counted orders, money given back by refunds of the range, and
-- receivable settlements (payments with receivable_id) paid in the range at the outlets asked.
with picked as (
    select o.id
    from orders o
    where o.business_id = @business_id
      and o.status in ('paid', 'partially_refunded', 'refunded')
      and o.closed_at >= @from_ts and o.closed_at < @to_ts
      and (sqlc.narg(outlet_ids)::uuid[] is null or o.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
), paid as (
    select p.method_code, count(*) as n, sum(p.amount) as amount
    from payments p
    where p.business_id = @business_id and p.status = 'captured' and p.order_id in (select id from picked)
    group by p.method_code
), collected as (
    select p.method_code, count(*) as n, sum(p.amount) as amount
    from payments p
    where p.business_id = @business_id and p.status = 'captured' and p.receivable_id is not null
      and p.created_at >= @from_ts and p.created_at < @to_ts
      and (sqlc.narg(outlet_ids)::uuid[] is null or p.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
    group by p.method_code
), back as (
    select rp.method_code, count(distinct r.id) as n, sum(rp.amount) as amount
    from refund_payments rp
    join refunds r on r.business_id = rp.business_id and r.id = rp.refund_id
    where rp.business_id = @business_id
      and r.created_at >= @from_ts and r.created_at < @to_ts
      and (sqlc.narg(outlet_ids)::uuid[] is null or r.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
    group by rp.method_code
), codes as (
    select method_code from paid
    union select method_code from collected
    union select method_code from back
)
select k.method_code, coalesce(m.name, k.method_code)::text as name, coalesce(m.kind, '')::text as kind,
       coalesce(paid.n, 0)::bigint as payment_count, coalesce(paid.amount, 0)::bigint as amount,
       coalesce(back.n, 0)::bigint as refund_count, coalesce(back.amount, 0)::bigint as refunded,
       coalesce(collected.n, 0)::bigint as collected_count, coalesce(collected.amount, 0)::bigint as collected
from codes k
left join payment_methods m on m.business_id = @business_id and m.code = k.method_code
left join paid on paid.method_code = k.method_code
left join collected on collected.method_code = k.method_code
left join back on back.method_code = k.method_code
order by coalesce(m.sort, 2147483647), k.method_code;

-- name: ShiftReport :many
-- Shifts opened in the range (like GET /v1/shifts), with the completed sales of each shift.
select s.id, s.outlet_id, o.name as outlet_name, d.code as device_code, s.status,
       ob.display_name as opened_by_name, cb.display_name as closed_by_name,
       s.opened_at, s.closed_at, s.opening_cash, s.expected_cash, s.counted_cash, s.variance,
       (select count(*) from orders x where x.business_id = s.business_id and x.shift_id = s.id
          and x.status in ('paid', 'partially_refunded', 'refunded'))::bigint as order_count,
       (select coalesce(sum(x.total), 0) from orders x where x.business_id = s.business_id and x.shift_id = s.id
          and x.status in ('paid', 'partially_refunded', 'refunded'))::bigint as sales_total
from shifts s
join outlets o on o.business_id = s.business_id and o.id = s.outlet_id
join devices d on d.business_id = s.business_id and d.id = s.device_id
join memberships ob on ob.business_id = s.business_id and ob.id = s.opened_by
left join memberships cb on cb.business_id = s.business_id and cb.id = s.closed_by
where s.business_id = @business_id
  and s.opened_at >= @from_ts and s.opened_at < @to_ts
  and (sqlc.narg(outlet_ids)::uuid[] is null or s.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
order by s.opened_at, s.id;

-- name: CashierReport :many
-- Per member: the counted orders they closed (or created, when nobody closed), the orders and lines
-- they voided in the range (voided_at), the refunds they made in the range (money back, refunds.total).
with sold as (
    select coalesce(o.closed_by, o.created_by) as member_id, count(*) as n, sum(o.total) as total
    from orders o
    where o.business_id = @business_id
      and o.status in ('paid', 'partially_refunded', 'refunded')
      and o.closed_at >= @from_ts and o.closed_at < @to_ts
      and (sqlc.narg(outlet_ids)::uuid[] is null or o.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
    group by 1
), voided as (
    select o.voided_by as member_id, count(*) as n
    from orders o
    where o.business_id = @business_id and o.status = 'voided'
      and o.voided_at >= @from_ts and o.voided_at < @to_ts
      and (sqlc.narg(outlet_ids)::uuid[] is null or o.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
    group by 1
), vlines as (
    select l.voided_by as member_id, count(*) filter (where o.status <> 'voided') as n, sum(l.gross) as amount
    from order_lines l
    join orders o on o.business_id = l.business_id and o.id = l.order_id
    where l.business_id = @business_id and l.status = 'voided'
      and l.voided_at >= @from_ts and l.voided_at < @to_ts
      and (sqlc.narg(outlet_ids)::uuid[] is null or o.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
    group by 1
), refs as (
    select r.created_by as member_id, count(*) as n, sum(r.total) as amount
    from refunds r
    where r.business_id = @business_id
      and r.created_at >= @from_ts and r.created_at < @to_ts
      and (sqlc.narg(outlet_ids)::uuid[] is null or r.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
    group by 1
), ids as (
    select member_id from sold
    union select member_id from voided
    union select member_id from vlines
    union select member_id from refs
)
select i.member_id::uuid as member_id, coalesce(m.display_name, '')::text as name,
       coalesce(sold.n, 0)::bigint as order_count, coalesce(sold.total, 0)::bigint as total_sales,
       coalesce(voided.n, 0)::bigint as void_count, coalesce(vlines.n, 0)::bigint as voided_lines,
       coalesce(vlines.amount, 0)::bigint as void_amount,
       coalesce(refs.n, 0)::bigint as refund_count, coalesce(refs.amount, 0)::bigint as refund_amount
from ids i
left join memberships m on m.business_id = @business_id and m.id = i.member_id
left join sold on sold.member_id = i.member_id
left join voided on voided.member_id = i.member_id
left join vlines on vlines.member_id = i.member_id
left join refs on refs.member_id = i.member_id
where i.member_id is not null
order by m.display_name, i.member_id;

-- name: ReceivableReport :many
-- Receivables created in the range, per customer, as they stand now. The outlet of a receivable is
-- the outlet of its order. today is the local date the overdue figures are measured against.
select r.customer_id, c.name,
       count(*)::bigint as receivable_count,
       sum(r.amount)::bigint as total,
       sum(r.paid_amount)::bigint as paid,
       coalesce(sum(r.amount - r.paid_amount) filter (where r.status = 'written_off'), 0)::bigint as written_off,
       coalesce(sum(r.amount - r.paid_amount) filter (where r.status = 'open'), 0)::bigint as outstanding,
       (min(r.due_date) filter (where r.status = 'open' and r.amount > r.paid_amount))::date as next_due_date,
       coalesce(sum(r.amount - r.paid_amount) filter (where r.status = 'open' and r.due_date < @today::date), 0)::bigint as overdue,
       (min(r.due_date) filter (where r.status = 'open' and r.amount > r.paid_amount and r.due_date < @today::date))::date as oldest_overdue
from receivables r
join customers c on c.business_id = r.business_id and c.id = r.customer_id
join orders o on o.business_id = r.business_id and o.id = r.order_id
where r.business_id = @business_id
  and r.created_at >= @from_ts and r.created_at < @to_ts
  and (sqlc.narg(outlet_ids)::uuid[] is null or o.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
group by r.customer_id, c.name
order by 7 desc, c.name, r.customer_id;

-- name: ReceivablesDue :one
-- Open receivables due on or before the day, whatever day they were made (owner summary).
select count(*)::bigint as n, coalesce(sum(r.amount - r.paid_amount), 0)::bigint as amount
from receivables r
join orders o on o.business_id = r.business_id and o.id = r.order_id
where r.business_id = @business_id and r.status = 'open' and r.amount > r.paid_amount
  and r.due_date <= @day::date
  and (sqlc.narg(outlet_ids)::uuid[] is null or o.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]));

-- name: LowStock :many
-- Tracked, not archived variants whose balance at an outlet is at or under their minimum, or
-- below zero (docs/specs/stock.md CORE-28 rule 3; min_stock reads 0 when the variant has none).
select v.id as variant_id, o.name as outlet_name, p.name as product_name, v.name as variant_name,
       b.on_hand::text as on_hand, coalesce(v.min_stock, 0)::text as min_stock
from stock_balances b
join product_variants v on v.business_id = b.business_id and v.id = b.variant_id
join products p on p.business_id = v.business_id and p.id = v.product_id
join outlets o on o.business_id = b.business_id and o.id = b.outlet_id
where b.business_id = @business_id
  and (b.on_hand < 0 or (v.min_stock is not null and b.on_hand <= v.min_stock))
  and v.archived_at is null and p.archived_at is null and p.track_stock and o.archived_at is null
  and (sqlc.narg(outlet_ids)::uuid[] is null or b.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
order by b.on_hand - coalesce(v.min_stock, 0), p.name, v.name, o.name
limit @max_rows;

-- name: LastClosedShift :many
-- The shift closed last at the outlets asked (zero or one row).
select s.id, o.name as outlet_name, d.code as device_code, s.closed_at, s.variance
from shifts s
join outlets o on o.business_id = s.business_id and o.id = s.outlet_id
join devices d on d.business_id = s.business_id and d.id = s.device_id
where s.business_id = @business_id and s.status = 'closed'
  and (sqlc.narg(outlet_ids)::uuid[] is null or s.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
order by s.closed_at desc, s.id desc
limit 1;

-- name: DeviceSync :many
-- Active devices of the outlets asked with their last push (null: never pushed).
select o.code as outlet_code, d.code as device_code, d.name, d.last_push_at
from devices d
join outlets o on o.business_id = d.business_id and o.id = d.outlet_id
where d.business_id = @business_id and d.revoked_at is null
  and (sqlc.narg(outlet_ids)::uuid[] is null or d.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
order by o.code, d.code;

-- name: CustomerReport :many
-- One row per customer with a sale closed or a refund made in [from_ts, to_ts) (PAR-04). Counted
-- sales are those of SalesTotals (paid, partially refunded, refunded; voided never); a refund counts
-- on the day it was made, at the outlet that made it. last_visit and outstanding are as they stand
-- now, inside the same outlet scope. outlet_ids null means every outlet.
with sold as (
    select o.customer_id, count(*)::bigint as n, sum(o.total)::bigint as total
    from orders o
    where o.business_id = @business_id and o.customer_id is not null
      and o.status in ('paid', 'partially_refunded', 'refunded')
      and o.closed_at >= @from_ts and o.closed_at < @to_ts
      and (sqlc.narg(outlet_ids)::uuid[] is null or o.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
    group by o.customer_id
), refunded as (
    select o.customer_id, sum(r.total)::bigint as total
    from refunds r
    join orders o on o.business_id = r.business_id and o.id = r.order_id
    where r.business_id = @business_id and o.customer_id is not null
      and r.created_at >= @from_ts and r.created_at < @to_ts
      and (sqlc.narg(outlet_ids)::uuid[] is null or r.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
    group by o.customer_id
), visits as (
    select o.customer_id, (max(o.closed_at))::timestamptz as last_at
    from orders o
    where o.business_id = @business_id and o.customer_id is not null
      and o.status in ('paid', 'partially_refunded', 'refunded')
      and (sqlc.narg(outlet_ids)::uuid[] is null or o.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
    group by o.customer_id
), owed as (
    select r.customer_id, sum(r.amount - r.paid_amount)::bigint as outstanding
    from receivables r
    join orders o on o.business_id = r.business_id and o.id = r.order_id
    where r.business_id = @business_id and r.status = 'open'
      and (sqlc.narg(outlet_ids)::uuid[] is null or o.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
    group by r.customer_id
)
select c.id as customer_id, c.name, c.phone,
       coalesce(s.n, 0)::bigint as order_count,
       coalesce(s.total, 0)::bigint as total_spent,
       coalesce(f.total, 0)::bigint as refunds,
       v.last_at as last_visit_at,
       coalesce(w.outstanding, 0)::bigint as outstanding
from customers c
left join sold s on s.customer_id = c.id
left join refunded f on f.customer_id = c.id
left join visits v on v.customer_id = c.id
left join owed w on w.customer_id = c.id
where c.business_id = @business_id and (s.customer_id is not null or f.customer_id is not null)
order by lower(c.name), c.id;

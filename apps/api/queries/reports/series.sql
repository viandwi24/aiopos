-- name: SalesDaily :many
-- The per-day series of the sales summary: the same orders and refunds as SalesTotals, grouped by
-- the local day (time zone tz) a sale was closed or a refund made. net_sales follows the summary:
-- line gross minus discounts minus refunds minus the tax inside prices. Only days with a sale or a
-- refund come back; the service fills the other days of the range with zeros.
with picked as (
    select o.id, (o.closed_at at time zone @tz::text)::date as day, o.discount_total, o.tax_total, o.tax_inclusive
    from orders o
    where o.business_id = @business_id
      and o.status in ('paid', 'partially_refunded', 'refunded')
      and o.closed_at >= @from_ts and o.closed_at < @to_ts
      and (sqlc.narg(outlet_ids)::uuid[] is null or o.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
), per_order as (
    select p.day, count(*)::bigint as n, coalesce(sum(p.discount_total), 0)::bigint as discounts,
           coalesce(sum(p.tax_total) filter (where p.tax_inclusive), 0)::bigint as tax_inside
    from picked p
    group by p.day
), line_gross as (
    select p.day, coalesce(sum(l.gross), 0)::bigint as v
    from order_lines l
    join picked p on p.id = l.order_id
    where l.business_id = @business_id and l.status = 'active'
    group by p.day
), refunded as (
    select (r.created_at at time zone @tz::text)::date as day,
           coalesce(sum(rl.amount - case when o.tax_inclusive then rl.tax_amount else 0 end), 0)::bigint as v
    from refund_lines rl
    join refunds r on r.business_id = rl.business_id and r.id = rl.refund_id
    join orders o on o.business_id = r.business_id and o.id = r.order_id
    where rl.business_id = @business_id
      and r.created_at >= @from_ts and r.created_at < @to_ts
      and (sqlc.narg(outlet_ids)::uuid[] is null or r.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
    group by 1
), days as (
    select day from per_order
    union
    select day from refunded
)
select d.day::date                                                     as day,
       coalesce(po.n, 0)::bigint                                       as order_count,
       (coalesce(lg.v, 0) - coalesce(po.discounts, 0) - coalesce(rf.v, 0) - coalesce(po.tax_inside, 0))::bigint as net_sales
from days d
left join per_order po on po.day = d.day
left join line_gross lg on lg.day = d.day
left join refunded rf on rf.day = d.day
order by d.day;

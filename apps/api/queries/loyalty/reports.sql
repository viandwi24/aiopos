-- Loyalty reports (PAR-08). Read only. Points come from the append-only ledger by the time they were
-- earned or spent (created_at) in the range; promo use comes from the order discounts of the orders the
-- standard reports count (paid, partially refunded or refunded, closed in the range).

-- name: PointsTotals :one
-- Points of the range by kind, over every customer.
select coalesce(sum(points) filter (where kind = 'earn'), 0)::bigint           as earned,
       coalesce(sum(points) filter (where kind = 'redeem'), 0)::bigint         as redeemed,
       coalesce(sum(points) filter (where kind = 'reverse_earn'), 0)::bigint   as reversed,
       coalesce(sum(points) filter (where kind = 'restore_redeem'), 0)::bigint as restored,
       coalesce(sum(points) filter (where kind = 'adjust'), 0)::bigint         as adjusted
from loyalty_points_ledger
where business_id = @business_id and created_at >= @from_ts and created_at < @to_ts;

-- name: PointsByCustomer :many
-- One row per customer with ledger rows in the range, and their balance now.
select l.customer_id, c.name, c.phone,
       coalesce(sum(l.points) filter (where l.kind = 'earn'), 0)::bigint           as earned,
       coalesce(sum(l.points) filter (where l.kind = 'redeem'), 0)::bigint         as redeemed,
       coalesce(sum(l.points) filter (where l.kind = 'reverse_earn'), 0)::bigint   as reversed,
       coalesce(sum(l.points) filter (where l.kind = 'restore_redeem'), 0)::bigint as restored,
       coalesce(sum(l.points) filter (where l.kind = 'adjust'), 0)::bigint         as adjusted,
       coalesce(b.points, 0)::bigint as balance
from loyalty_points_ledger l
join customers c on c.business_id = l.business_id and c.id = l.customer_id
left join loyalty_balances b on b.business_id = l.business_id and b.customer_id = l.customer_id
where l.business_id = @business_id and l.created_at >= @from_ts and l.created_at < @to_ts
group by l.customer_id, c.name, c.phone, b.points
order by sum(l.points) desc, c.name, l.customer_id;

-- name: PointsOutstanding :one
-- Points held by customers now and how many customers hold some.
select coalesce(sum(points), 0)::bigint as points, (count(*) filter (where points > 0))::bigint as members
from loyalty_balances where business_id = @business_id;

-- name: PromoUsage :many
-- Per promo: orders that carry its discount, the discount given and the value of those orders. The
-- promo id is the tail of the discount reason ("modul:promo:<id>"); a reason that is not a uuid, or a
-- promo that no longer exists, is listed under a null id with the reason as its name.
with picked as (
    select o.id, o.total
    from orders o
    where o.business_id = @business_id
      and o.status in ('paid', 'partially_refunded', 'refunded')
      and o.closed_at >= @from_ts and o.closed_at < @to_ts
      and (sqlc.narg(outlet_ids)::uuid[] is null or o.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
), used as (
    select d.order_id, d.reason, d.amount, p.total,
           case when substring(d.reason from 13) ~* '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
                then substring(d.reason from 13)::uuid end as promo_id
    from order_discounts d
    join picked p on p.id = d.order_id
    where d.business_id = @business_id and d.reason like 'modul:promo:%'
)
select (u.promo_id is not null)::boolean as has_promo,
       coalesce(u.promo_id, '00000000-0000-0000-0000-000000000000'::uuid)::uuid as promo_id,
       coalesce(max(lp.name), max(u.reason))::text as name,
       (count(lp.id) > 0 and bool_and(lp.id is null or lp.archived_at is not null))::boolean as archived,
       count(distinct u.order_id)::bigint as order_count,
       coalesce(sum(u.amount), 0)::bigint as discount,
       coalesce(sum(u.total), 0)::bigint as sales
from used u
left join loyalty_promos lp on lp.business_id = @business_id and lp.id = u.promo_id
group by u.promo_id, case when u.promo_id is null then u.reason end
order by sum(u.amount) desc, 2;

-- name: PromoUsageTotals :one
-- The same orders counted once, whatever number of promos they carry.
with picked as (
    select o.id, o.total
    from orders o
    where o.business_id = @business_id
      and o.status in ('paid', 'partially_refunded', 'refunded')
      and o.closed_at >= @from_ts and o.closed_at < @to_ts
      and (sqlc.narg(outlet_ids)::uuid[] is null or o.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
), per_order as (
    select p.id, p.total, sum(d.amount) as amount
    from picked p
    join order_discounts d on d.business_id = @business_id and d.order_id = p.id and d.reason like 'modul:promo:%'
    group by p.id, p.total
)
select count(*)::bigint as order_count, coalesce(sum(amount), 0)::bigint as discount, coalesce(sum(total), 0)::bigint as sales
from per_order;

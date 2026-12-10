-- Cash basis of the sales summary (PAR-23): what the summary changes when the owner asks for
-- basis=cash instead of accrual. Read only, tenant read transaction.

-- name: CashBasisDaily :many
-- Per local day (time zone tz): kasbon_sold is what completed sales closed that day put on kasbon
-- (captured payments of method kind receivable on those orders); collected is what customers paid
-- that day to settle a kasbon (captured payments that carry a receivable_id), whenever the sale was
-- made. Same outlet filter and same orders as SalesTotals. Only days with either come back.
with sold as (
    select (o.closed_at at time zone @tz::text)::date as day, sum(p.amount)::bigint as v
    from orders o
    join payments p on p.business_id = o.business_id and p.order_id = o.id
    where o.business_id = @business_id
      and o.status in ('paid', 'partially_refunded', 'refunded')
      and o.closed_at >= @from_ts and o.closed_at < @to_ts
      and p.status = 'captured' and p.method_code = 'receivable'
      and (sqlc.narg(outlet_ids)::uuid[] is null or o.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
    group by 1
), settled as (
    select (p.created_at at time zone @tz::text)::date as day, sum(p.amount)::bigint as v
    from payments p
    where p.business_id = @business_id
      and p.receivable_id is not null and p.status = 'captured'
      and p.created_at >= @from_ts and p.created_at < @to_ts
      and (sqlc.narg(outlet_ids)::uuid[] is null or p.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
    group by 1
), days as (
    select day from sold union select day from settled
)
select d.day::date as day,
       coalesce(s.v, 0)::bigint as kasbon_sold,
       coalesce(t.v, 0)::bigint as collected
from days d
left join sold s on s.day = d.day
left join settled t on t.day = d.day
order by d.day;

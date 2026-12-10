-- Extra reports (PAR-08): refunds and voids as a list, and visitors by hour, weekday, day or month. Read
-- only, in a tenant read transaction. They count what SalesTotals and CashierReport count (see
-- standard.sql): sales are orders in status paid, partially_refunded or refunded closed in [from_ts, to_ts);
-- a refund counts on the day it was made, at the outlet that made it; a void on the day of voided_at.
-- outlet_ids null = every outlet, empty = none. Keep these filters equal to the standard reports.

-- name: RefundEntries :many
-- One row per refund made in the range. items_value is the value of its lines without the tax inside the
-- price (the term SalesTotals uses for refunds), so the rows add up to the summary's refunds.
select r.id, r.order_id, o.number as order_number, r.created_at, r.total, r.reason_code, r.reason_note,
       r.outlet_id, ou.name as outlet_name,
       r.created_by, coalesce(cm.display_name, '')::text as created_by_name,
       r.approved_by, coalesce(am.display_name, '')::text as approved_by_name,
       coalesce((select sum(rl.amount - case when o.tax_inclusive then rl.tax_amount else 0 end)
                 from refund_lines rl where rl.business_id = r.business_id and rl.refund_id = r.id), 0)::bigint as items_value
from refunds r
join orders o on o.business_id = r.business_id and o.id = r.order_id
join outlets ou on ou.business_id = r.business_id and ou.id = r.outlet_id
left join memberships cm on cm.business_id = r.business_id and cm.id = r.created_by
left join memberships am on am.business_id = r.business_id and am.id = r.approved_by
where r.business_id = @business_id
  and r.created_at >= @from_ts and r.created_at < @to_ts
  and (sqlc.narg(outlet_ids)::uuid[] is null or r.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
order by r.created_at desc, r.id;

-- name: RefundEntryLines :many
-- The lines given back by those refunds.
select rl.refund_id, ol.product_name, ol.variant_name, rl.qty::text as qty, rl.amount
from refund_lines rl
join refunds r on r.business_id = rl.business_id and r.id = rl.refund_id
join order_lines ol on ol.business_id = rl.business_id and ol.id = rl.order_line_id
where rl.business_id = @business_id
  and r.created_at >= @from_ts and r.created_at < @to_ts
  and (sqlc.narg(outlet_ids)::uuid[] is null or r.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
order by rl.refund_id, ol.created_at, ol.id;

-- name: VoidedOrderEntries :many
-- One row per order voided whole in the range.
select o.id, o.number, o.voided_at, o.void_reason, o.void_reason_note, o.outlet_id, ou.name as outlet_name,
       o.voided_by, coalesce(vm.display_name, '')::text as voided_by_name,
       o.void_approved_by, coalesce(am.display_name, '')::text as approved_by_name
from orders o
join outlets ou on ou.business_id = o.business_id and ou.id = o.outlet_id
left join memberships vm on vm.business_id = o.business_id and vm.id = o.voided_by
left join memberships am on am.business_id = o.business_id and am.id = o.void_approved_by
where o.business_id = @business_id and o.status = 'voided'
  and o.voided_at >= @from_ts and o.voided_at < @to_ts
  and (sqlc.narg(outlet_ids)::uuid[] is null or o.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
order by o.voided_at desc, o.id;

-- name: VoidedLineEntries :many
-- Every voided line of the range: the lines of a voided order too (order_status = 'voided'), which the
-- service folds into the order's entry. Their gross adds up to CashierReport's void amount.
select l.id, l.order_id, o.number as order_number, o.status as order_status, o.outlet_id, ou.name as outlet_name,
       l.voided_at, l.void_reason, l.void_reason_note,
       l.voided_by, coalesce(vm.display_name, '')::text as voided_by_name,
       l.void_approved_by, coalesce(am.display_name, '')::text as approved_by_name,
       l.product_name, l.variant_name, l.qty::text as qty, l.gross
from order_lines l
join orders o on o.business_id = l.business_id and o.id = l.order_id
join outlets ou on ou.business_id = o.business_id and ou.id = o.outlet_id
left join memberships vm on vm.business_id = l.business_id and vm.id = l.voided_by
left join memberships am on am.business_id = l.business_id and am.id = l.void_approved_by
where l.business_id = @business_id and l.status = 'voided'
  and l.voided_at >= @from_ts and l.voided_at < @to_ts
  and (sqlc.narg(outlet_ids)::uuid[] is null or o.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
order by l.voided_at desc, l.id;

-- name: VisitorBuckets :many
-- Counted orders grouped by the local time (zone tz) they were closed: grp is hour (00..23), weekday
-- (ISO 1 = Monday .. 7 = Sunday), day (YYYY-MM-DD) or month (YYYY-MM). total is the order total, so the
-- buckets add up to SalesTotals' total_sales and order_count. Only buckets with an order come back.
select b.bucket::text as bucket, count(*)::bigint as order_count, coalesce(sum(b.total), 0)::bigint as total_sales
from (
    select case @grp::text
               when 'hour' then to_char(o.closed_at at time zone @tz::text, 'HH24')
               when 'weekday' then extract(isodow from o.closed_at at time zone @tz::text)::int::text
               when 'day' then to_char(o.closed_at at time zone @tz::text, 'YYYY-MM-DD')
               else to_char(o.closed_at at time zone @tz::text, 'YYYY-MM')
           end as bucket, o.total
    from orders o
    where o.business_id = @business_id
      and o.status in ('paid', 'partially_refunded', 'refunded')
      and o.closed_at >= @from_ts and o.closed_at < @to_ts
      and (sqlc.narg(outlet_ids)::uuid[] is null or o.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
) b
group by b.bucket
order by b.bucket;

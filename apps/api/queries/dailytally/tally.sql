-- Module insights.daily_tally. Every query runs inside a tenant transaction (row level security
-- decides the business; business_id is still passed so the primary key and the plan stay tight).

-- name: AddPaidOrder :exec
-- One sale into its hour. The subscriber's delivery row commits with this write, so a resent
-- event is not added twice (events.md section 2).
insert into insights_daily_tally (business_id, outlet_id, hour_start, order_count, revenue)
values (@business_id, @outlet_id, @hour_start, 1, @revenue)
on conflict (business_id, outlet_id, hour_start)
do update set order_count = insights_daily_tally.order_count + 1,
              revenue = insights_daily_tally.revenue + excluded.revenue;

-- name: HoursBetween :many
-- UTC hour buckets in [from_ts, to_ts), for the outlets in outlet_ids (nil: all, see platform/auth
-- OutletScope.Filter). An empty list is a caller with no outlet: nothing.
select hour_start, sum(order_count)::bigint as order_count, sum(revenue)::bigint as revenue
from insights_daily_tally
where business_id = @business_id
  and hour_start >= @from_ts and hour_start < @to_ts
  and (sqlc.narg('outlet_ids')::uuid[] is null or outlet_id = any(sqlc.narg('outlet_ids')::uuid[]))
group by hour_start
order by hour_start;

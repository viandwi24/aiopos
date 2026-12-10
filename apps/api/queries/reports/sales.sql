-- Sales reports (issue #150). Read only, inside a tenant read transaction: row level security decides
-- the business, business_id is still named so the indexes lead with it.

-- name: SalesTotals :one
-- Completed sales (paid, later refunded or not) closed in [from_ts, to_ts), all outlets or the given
-- ones. A resent sale is one row (orders are unique per business and id), so a replay changes no
-- figure. Voided orders and lines never count. Refunds count on the day of the refund, not of the
-- sale (CORE-24, reports spec rule 2), at the outlet that refunded: the value of the lines given back,
-- without the tax inside the price (like net_sales). outlet_ids null means every outlet; an empty
-- array means none.
with picked as (
    select o.id, o.discount_total, o.service_charge_total, o.tax_total, o.tax_inclusive, o.total
    from orders o
    where o.business_id = @business_id
      and o.status in ('paid', 'partially_refunded', 'refunded')
      and o.closed_at >= @from_ts and o.closed_at < @to_ts
      and (sqlc.narg(outlet_ids)::uuid[] is null or o.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
), line_gross as (
    select coalesce(sum(l.gross), 0) as v
    from order_lines l
    where l.business_id = @business_id and l.status = 'active'
      and l.order_id in (select id from picked)
), pays as (
    select count(*) as n
    from payments p
    where p.business_id = @business_id and p.status = 'captured'
      and p.order_id in (select id from picked)
), refunded as (
    -- Summed from refund_lines, like the per-product report, so the two always agree.
    select coalesce(sum(rl.amount - case when o.tax_inclusive then rl.tax_amount else 0 end), 0) as v
    from refund_lines rl
    join refunds r on r.business_id = rl.business_id and r.id = rl.refund_id
    join orders o on o.business_id = r.business_id and o.id = r.order_id
    where rl.business_id = @business_id
      and r.created_at >= @from_ts and r.created_at < @to_ts
      and (sqlc.narg(outlet_ids)::uuid[] is null or r.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
)
select count(*)::bigint                                                    as order_count,
       (select v from line_gross)::bigint                                  as gross_sales,
       coalesce(sum(discount_total), 0)::bigint                            as discounts,
       (select v from refunded)::bigint                                    as refunds,
       coalesce(sum(tax_total), 0)::bigint                                 as tax,
       coalesce(sum(tax_total) filter (where tax_inclusive), 0)::bigint    as tax_inside_price,
       coalesce(sum(service_charge_total), 0)::bigint                      as service_charge,
       coalesce(sum(total), 0)::bigint                                     as total_sales,
       (select n from pays)::bigint                                        as payment_count
from picked;

-- name: DevicesNotSynced :many
-- Active devices of the counted outlets that may still hold sales of the range: their last push
-- (device.heartbeat counts; never pushed = paired_at) is older than stale_before (now minus the
-- warning delay) and before the end of the range. A device that pushed after the range ended has
-- sent everything of it. Revoked devices are left out: what they still send is held for review.
select o.code as outlet_code, d.code as device_code
from devices d
join outlets o on o.business_id = d.business_id and o.id = d.outlet_id
where d.business_id = @business_id
  and d.revoked_at is null
  and coalesce(d.last_push_at, d.paired_at) < least(@stale_before::timestamptz, @to_ts::timestamptz)
  and d.paired_at < @to_ts::timestamptz
  and (sqlc.narg(outlet_ids)::uuid[] is null or d.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
order by o.code, d.code;

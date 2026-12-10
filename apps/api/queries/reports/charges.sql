-- Tax and fee reports (PAR-16). Read only, in a tenant read transaction. They count the orders and refunds the
-- standard reports count (see standard.sql and extra.sql): sales are orders in status paid, partially_refunded or
-- refunded closed in [from_ts, to_ts); a refund counts on the day it was made, at the outlet that made it, so tax
-- and fees net of refunds are those of the days they happened. outlet_ids null = every outlet, empty = none.
-- orders.charges / refunds.charges hold the amount of each tax and fee (migration 0059); an order with one tax and
-- no fee has none, and its tax is orders.tax_total, named by a stored charges.tax_name when there is one, else the neutral
-- "Pajak" (never today's setting, so renaming the tax does not rename old periods).

-- name: TaxSalesByTax :many
-- Per tax of the sales of the range: the base it was computed on (for an order with a single tax, which stores no
-- per-tax base, the taxable value computed from its lines), the amount and the number of orders.
with picked as (
    select o.id, o.charges, o.tax_total,
           -- taxable value, as sales/money defines it: net of the active non-exempt lines (after both discounts), plus the
           -- service charge when the tax includes it; prices that include tax: without the tax itself.
           (coalesce((select sum(l.net) from order_lines l
                      where l.business_id = o.business_id and l.order_id = o.id and l.status = 'active' and not l.tax_exempt), 0)
            + case when o.tax_includes_service then o.service_charge_total else 0 end
            - case when o.tax_inclusive then o.tax_total else 0 end)::bigint as taxable
    from orders o
    where o.business_id = @business_id
      and o.status in ('paid', 'partially_refunded', 'refunded')
      and o.closed_at >= @from_ts and o.closed_at < @to_ts
      and (sqlc.narg(outlet_ids)::uuid[] is null or o.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
), taxes as (
    select p.id, t.value ->> 'name' as name, (t.value ->> 'rate_bp')::bigint as rate_bp,
           (t.value ->> 'base')::bigint as base, (t.value ->> 'amount')::bigint as amount
    from picked p
    cross join lateral jsonb_array_elements(p.charges -> 'taxes') as t(value)
    where p.charges ? 'taxes'
    union all
    select p.id, coalesce(nullif(p.charges ->> 'tax_name', ''), 'Pajak'), null::bigint,
           p.taxable, p.tax_total
    from picked p
    where not (p.charges ? 'taxes') and p.tax_total > 0
)
select name::text as name, count(distinct id)::bigint as order_count,
       coalesce(sum(base), 0)::bigint as base, bool_and(base is not null)::bool as base_known,
       coalesce(sum(amount), 0)::bigint as amount, coalesce(min(rate_bp), 0)::bigint as rate_bp, (min(rate_bp) is distinct from max(rate_bp))::bool as rate_mixed
from taxes
group by name
order by min(name), name;

-- name: TaxRefundedByTax :many
-- What refunds of the range gave back per tax.
with picked as (
    select r.id, r.charges, r.tax
    from refunds r
    where r.business_id = @business_id
      and r.created_at >= @from_ts and r.created_at < @to_ts
      and (sqlc.narg(outlet_ids)::uuid[] is null or r.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
), taxes as (
    select t.value ->> 'name' as name, (t.value ->> 'amount')::bigint as amount
    from picked p
    cross join lateral jsonb_array_elements(p.charges -> 'taxes') as t(value)
    where p.charges ? 'taxes'
    union all
    select coalesce(nullif(p.charges ->> 'tax_name', ''), 'Pajak'), p.tax
    from picked p
    where not (p.charges ? 'taxes') and p.tax > 0
)
select name::text as name, coalesce(sum(amount), 0)::bigint as amount
from taxes
group by name;

-- name: FeeSalesByFee :many
select (f.value ->> 'name')::text as name, count(distinct o.id)::bigint as order_count, coalesce(sum((f.value ->> 'amount')::bigint), 0)::bigint as amount
from orders o
cross join lateral jsonb_array_elements(o.charges -> 'fees') as f(value)
where o.business_id = @business_id
  and o.charges ? 'fees'
  and o.status in ('paid', 'partially_refunded', 'refunded')
  and o.closed_at >= @from_ts and o.closed_at < @to_ts
  and (sqlc.narg(outlet_ids)::uuid[] is null or o.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
group by f.value ->> 'name'
order by f.value ->> 'name';

-- name: FeeRefundedByFee :many
select (f.value ->> 'name')::text as name, coalesce(sum((f.value ->> 'amount')::bigint), 0)::bigint as amount
from refunds r
cross join lateral jsonb_array_elements(r.charges -> 'fees') as f(value)
where r.business_id = @business_id
  and r.charges ? 'fees'
  and r.created_at >= @from_ts and r.created_at < @to_ts
  and (sqlc.narg(outlet_ids)::uuid[] is null or r.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
group by f.value ->> 'name';

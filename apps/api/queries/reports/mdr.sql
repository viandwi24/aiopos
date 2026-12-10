-- name: MdrPaymentGroups :many
-- Captured payments of the range grouped by local day, method and amount, each group with the MDR rate that
-- was in force on that day (the latest effective_from not after the day; the newest row wins on a tie). No
-- rate row: rate_set is false and the group counts as gross only. Cash and receivables carry no MDR.
select (p.created_at at time zone b.timezone)::date as day,
       p.method_code, coalesce(m.name, p.method_code)::text as method_name, coalesce(m.sort, 2147483647)::int as method_sort,
       p.amount, count(*)::bigint as n,
       coalesce(r.pct_bp, 0)::int as pct_bp, coalesce(r.fixed_amount, 0)::bigint as fixed_amount, (r.id is not null)::bool as rate_set
from payments p
join businesses b on b.id = p.business_id
left join payment_methods m on m.business_id = p.business_id and m.code = p.method_code
left join lateral (
    select x.id, x.pct_bp, x.fixed_amount
    from payment_mdr_rates x
    where x.business_id = p.business_id and x.method_code = p.method_code
      and x.effective_from <= (p.created_at at time zone b.timezone)::date
    order by x.effective_from desc, x.created_at desc, x.id desc
    limit 1
) r on true
where p.business_id = @business_id and p.status = 'captured'
  and p.created_at >= @from_ts::timestamptz and p.created_at < @to_ts::timestamptz
  and p.method_code not in ('cash', 'receivable')
  and coalesce(m.kind, '') not in ('cash', 'receivable')
  and (sqlc.narg(outlet_ids)::uuid[] is null or p.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
group by 1, p.method_code, m.name, m.sort, p.amount, r.id, r.pct_bp, r.fixed_amount
order by 1, 4, p.method_code, p.amount;

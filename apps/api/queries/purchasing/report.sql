-- Module inventory.purchasing (MOD-07, PAR-13): the purchasing report. Dates are days of the business time zone,
-- both ends included. Outlet scope as everywhere in the module.

-- name: ReportReceipts :many
-- What was received, per supplier and day.
select r.supplier_id, s.name as supplier_name, (timezone(@tz::text, r.received_at))::date as day,
       count(*)::bigint as docs, coalesce(sum(r.total), 0)::bigint as total
from purchase_receipts r
join purchase_suppliers s on s.business_id = r.business_id and s.id = r.supplier_id
where r.business_id = @business_id
  and (@all_outlets::boolean or r.outlet_id = any(@outlets::uuid[]))
  and (sqlc.narg('supplier_id')::uuid is null or r.supplier_id = sqlc.narg('supplier_id')::uuid)
  and (timezone(@tz::text, r.received_at))::date between @from_day::date and @to_day::date
group by r.supplier_id, s.name, (timezone(@tz::text, r.received_at))::date;

-- name: ReportReturns :many
-- What was sent back (sent returns only), per supplier and day of sending.
select r.supplier_id, s.name as supplier_name, (timezone(@tz::text, r.sent_at))::date as day,
       count(*)::bigint as docs, coalesce(sum(r.total), 0)::bigint as total
from purchase_returns r
join purchase_suppliers s on s.business_id = r.business_id and s.id = r.supplier_id
where r.business_id = @business_id and r.status = 'sent'
  and (@all_outlets::boolean or r.outlet_id = any(@outlets::uuid[]))
  and (sqlc.narg('supplier_id')::uuid is null or r.supplier_id = sqlc.narg('supplier_id')::uuid)
  and (timezone(@tz::text, r.sent_at))::date between @from_day::date and @to_day::date
group by r.supplier_id, s.name, (timezone(@tz::text, r.sent_at))::date;

-- name: ReportSuppliersOwed :many
-- What is still owed per supplier now (not limited to the period: hutang has no period).
select b.supplier_id, coalesce(sum(b.amount - b.paid), 0)::bigint as owed
from supplier_bills b
join purchase_receipts r on r.business_id = b.business_id and r.id = b.receipt_id
where b.business_id = @business_id and b.paid < b.amount
  and (@all_outlets::boolean or r.outlet_id = any(@outlets::uuid[]))
group by b.supplier_id;

-- Module inventory.purchasing (MOD-07): hutang supplier. A bill comes from a receipt; payments are
-- append-only and the paid total is kept in the same transaction as each payment.
-- Outlet scope: a bill belongs to the outlet of its receipt.

-- name: InsertBill :one
-- No row when the receipt has a bill already.
insert into supplier_bills (id, business_id, supplier_id, receipt_id, number, amount, due_date)
values (@id, @business_id, @supplier_id, @receipt_id, @number, @amount, @due_date)
on conflict do nothing
returning id;

-- name: GetBillForUpdate :one
select b.*, r.outlet_id
from supplier_bills b
join purchase_receipts r on r.business_id = b.business_id and r.id = b.receipt_id
where b.business_id = @business_id and b.id = @id
for update of b;

-- name: ListBills :many
select b.*, s.name as supplier_name, r.outlet_id, r.order_id, (b.amount - b.paid)::bigint as balance
from supplier_bills b
join purchase_suppliers s on s.business_id = b.business_id and s.id = b.supplier_id
join purchase_receipts r on r.business_id = b.business_id and r.id = b.receipt_id
where b.business_id = @business_id
  and (@all_outlets::boolean or r.outlet_id = any(@outlets::uuid[]))
  and (sqlc.narg('id')::uuid is null or b.id = sqlc.narg('id')::uuid)
  and (sqlc.narg('supplier_id')::uuid is null or b.supplier_id = sqlc.narg('supplier_id')::uuid)
  and (@status::text = 'all'
       or (@status::text = 'open' and b.paid < b.amount)
       or (@status::text = 'overdue' and b.paid < b.amount and b.due_date < @today::date)
       or (@status::text = 'paid' and b.paid = b.amount))
order by case when b.paid < b.amount then 0 else 1 end, b.due_date, b.created_at, b.id
limit @row_limit offset @row_offset;

-- name: AddPaid :one
-- No row when the payment would pass the amount of the bill.
update supplier_bills set paid = paid + @amount
where business_id = @business_id and id = @id and paid + @amount <= amount
returning paid;

-- name: InsertPayment :one
-- No row when the id exists already.
insert into supplier_payments (id, business_id, bill_id, supplier_id, amount, method, paid_at, note, created_by)
values (@id, @business_id, @bill_id, @supplier_id, @amount, @method, @paid_at, sqlc.narg('note'), sqlc.narg('created_by'))
on conflict (id) do nothing
returning id;

-- name: GetPayment :one
select * from supplier_payments where business_id = @business_id and id = @id;

-- name: PaymentsOfBill :many
select * from supplier_payments where business_id = @business_id and bill_id = @bill_id order by paid_at, id;

-- name: PayablesSummary :one
-- Everything still owed, split by how late it is. The caller passes the dates (business time):
-- today, soon = today + 7 days, d30 / d60 / d90 = today minus 30 / 60 / 90 days.
select coalesce(sum(b.amount - b.paid), 0)::bigint as outstanding,
       count(*)::bigint as open_count,
       coalesce(sum(b.amount - b.paid) filter (where b.due_date < @today::date), 0)::bigint as overdue,
       count(*) filter (where b.due_date < @today::date)::bigint as overdue_count,
       coalesce(sum(b.amount - b.paid) filter (where b.due_date >= @today::date and b.due_date <= @soon::date), 0)::bigint as due_soon,
       count(*) filter (where b.due_date >= @today::date and b.due_date <= @soon::date)::bigint as due_soon_count,
       coalesce(sum(b.amount - b.paid) filter (where b.due_date >= @today::date), 0)::bigint as bucket_current,
       coalesce(sum(b.amount - b.paid) filter (where b.due_date < @today::date and b.due_date >= @d30::date), 0)::bigint as bucket_1_30,
       coalesce(sum(b.amount - b.paid) filter (where b.due_date < @d30::date and b.due_date >= @d60::date), 0)::bigint as bucket_31_60,
       coalesce(sum(b.amount - b.paid) filter (where b.due_date < @d60::date and b.due_date >= @d90::date), 0)::bigint as bucket_61_90,
       coalesce(sum(b.amount - b.paid) filter (where b.due_date < @d90::date), 0)::bigint as bucket_over_90
from supplier_bills b
join purchase_receipts r on r.business_id = b.business_id and r.id = b.receipt_id
where b.business_id = @business_id and b.paid < b.amount
  and (@all_outlets::boolean or r.outlet_id = any(@outlets::uuid[]));

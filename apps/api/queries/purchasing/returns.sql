-- Module inventory.purchasing (MOD-07, PAR-13): returns to a supplier, credit notes, cost method and average cost.
-- Outlet scope: a return and its credit note belong to the outlet of the return.

-- name: CountReturns :one
select count(*)::bigint from purchase_returns where business_id = @business_id;

-- name: InsertReturn :one
-- No row when the id exists already.
insert into purchase_returns (id, business_id, number, supplier_id, outlet_id, note, total, created_by)
values (@id, @business_id, @number, @supplier_id, @outlet_id, sqlc.narg('note'), @total, sqlc.narg('created_by'))
on conflict (id) do nothing
returning id;

-- name: GetReturnForUpdate :one
select * from purchase_returns where business_id = @business_id and id = @id for update;

-- name: ReturnHeaders :many
select r.*, s.name as supplier_name, ou.name as outlet_name,
       (select count(*) from purchase_return_lines l where l.business_id = r.business_id and l.return_id = r.id)::bigint as line_count,
       c.id as credit_id, c.amount as credit_amount, c.used as credit_used
from purchase_returns r
join purchase_suppliers s on s.business_id = r.business_id and s.id = r.supplier_id
join outlets ou on ou.business_id = r.business_id and ou.id = r.outlet_id
left join supplier_credits c on c.business_id = r.business_id and c.return_id = r.id
where r.business_id = @business_id
  and (@all_outlets::boolean or r.outlet_id = any(@outlets::uuid[]))
  and (sqlc.narg('id')::uuid is null or r.id = sqlc.narg('id')::uuid)
  and (@status::text = '' or r.status = @status::text)
  and (sqlc.narg('supplier_id')::uuid is null or r.supplier_id = sqlc.narg('supplier_id')::uuid)
order by r.created_at desc, r.id desc
limit @row_limit offset @row_offset;

-- name: ReturnLines :many
select * from purchase_return_lines where business_id = @business_id and return_id = @return_id order by position, id;

-- name: DeleteReturnLines :exec
-- Only the lines of a draft: a sent or cancelled return is a record and never changes (also guarded in the service).
delete from purchase_return_lines l where l.business_id = @business_id and l.return_id = @return_id
  and exists (select 1 from purchase_returns r where r.business_id = l.business_id and r.id = l.return_id and r.status = 'draft');

-- name: InsertReturnLine :exec
insert into purchase_return_lines (id, business_id, return_id, position, variant_id, name, qty, unit_cost, line_total)
select @id, @business_id, @return_id, @position, @variant_id, @name, @qty, @unit_cost, @line_total
where exists (select 1 from purchase_returns r where r.business_id = @business_id and r.id = @return_id and r.status = 'draft');

-- name: UpdateReturnDraft :exec
update purchase_returns
set supplier_id = @supplier_id, outlet_id = @outlet_id, note = sqlc.narg('note'), total = @total, updated_at = now()
where business_id = @business_id and id = @id and status = 'draft';

-- name: MarkReturnSent :exec
update purchase_returns
set status = 'sent', settlement = @settlement, sent_at = @sent_at, updated_at = now()
where business_id = @business_id and id = @id and status = 'draft';

-- name: MarkReturnCancelled :exec
update purchase_returns set status = 'cancelled', cancelled_at = now(), updated_at = now()
where business_id = @business_id and id = @id and status = 'draft';

-- name: LastPurchaseCosts :many
-- The unit cost of the latest receipt of each variant from this supplier: the default price of a return line.
select distinct on (l.item_id) l.item_id as variant_id, l.unit_cost
from purchase_receipt_lines l
join purchase_receipts r on r.business_id = l.business_id and r.id = l.receipt_id
where l.business_id = @business_id and r.supplier_id = @supplier_id and l.item_kind = 'variant'
  and l.item_id = any(@ids::uuid[]) and l.unit_cost > 0
order by l.item_id, r.received_at desc, r.id desc;

-- name: MaxPurchaseCosts :many
-- The highest unit cost ever received of each variant from this supplier: the ceiling of a return line's price (a credit
-- note above what was paid would inflate the supplier credit and the inventory journal).
select l.item_id as variant_id, max(l.unit_cost)::bigint as unit_cost
from purchase_receipt_lines l
join purchase_receipts r on r.business_id = l.business_id and r.id = l.receipt_id
where l.business_id = @business_id and r.supplier_id = @supplier_id and l.item_kind = 'variant'
  and l.item_id = any(@ids::uuid[])
group by l.item_id;

-- name: LockVariantsForCost :many
-- Serialises two receipts that average the cost of the same variant (rows locked in id order, no deadlock).
select id from product_variants where business_id = @business_id and id = any(@ids::uuid[]) order by id for update;

-- name: InsertCredit :one
-- No row when the return has a credit note already.
insert into supplier_credits (id, business_id, supplier_id, return_id, number, amount)
values (@id, @business_id, @supplier_id, @return_id, @number, @amount)
on conflict do nothing
returning id;

-- name: GetCreditForUpdate :one
select c.*, r.outlet_id
from supplier_credits c
join purchase_returns r on r.business_id = c.business_id and r.id = c.return_id
where c.business_id = @business_id and c.id = @id
for update of c;

-- name: ListCredits :many
select c.*, s.name as supplier_name, r.outlet_id, (c.amount - c.used)::bigint as balance
from supplier_credits c
join purchase_suppliers s on s.business_id = c.business_id and s.id = c.supplier_id
join purchase_returns r on r.business_id = c.business_id and r.id = c.return_id
where c.business_id = @business_id
  and (@all_outlets::boolean or r.outlet_id = any(@outlets::uuid[]))
  and (sqlc.narg('supplier_id')::uuid is null or c.supplier_id = sqlc.narg('supplier_id')::uuid)
  and (@only_open::boolean = false or c.used < c.amount)
order by c.created_at desc, c.id desc
limit @row_limit offset @row_offset;

-- name: AddCreditUsed :one
-- No row when the use would pass the amount of the credit note.
update supplier_credits set used = used + @amount
where business_id = @business_id and id = @id and used + @amount <= amount
returning used;

-- name: InsertCreditUse :one
-- No row when the id exists already.
insert into supplier_credit_uses (id, business_id, credit_id, bill_id, payment_id, amount, created_by)
values (@id, @business_id, @credit_id, @bill_id, @payment_id, @amount, sqlc.narg('created_by'))
on conflict (id) do nothing
returning id;

-- name: GetCreditUse :one
select * from supplier_credit_uses where business_id = @business_id and id = @id;

-- name: OpenBillsOfSupplierOutlet :many
-- The open bills a return settles against, oldest due first, locked.
select b.id, b.supplier_id, b.receipt_id, b.number, b.amount, b.paid, b.due_date, r.outlet_id
from supplier_bills b
join purchase_receipts r on r.business_id = b.business_id and r.id = b.receipt_id
where b.business_id = @business_id and b.supplier_id = @supplier_id and r.outlet_id = @outlet_id and b.paid < b.amount
order by b.due_date, b.created_at, b.id
for update of b;

-- name: InsertAuditLog :exec
insert into audit_log (business_id, actor_membership_id, actor_user_id, action, target_type, target_id, data)
values (@business_id, @actor_membership_id, @actor_user_id, @action, @target_type, @target_id, @data);

-- name: GetSettings :one
select * from purchasing_settings where business_id = @business_id;

-- name: UpsertSettings :one
insert into purchasing_settings (business_id, cost_method, updated_by, updated_at)
values (@business_id, @cost_method, sqlc.narg('updated_by'), now())
on conflict (business_id) do update set cost_method = excluded.cost_method, updated_by = excluded.updated_by, updated_at = now()
returning *;

-- name: UpsertVariantCost :exec
insert into purchasing_variant_costs (business_id, variant_id, average_cost, last_cost, qty_milli, receipt_id, updated_at)
values (@business_id, @variant_id, @average_cost, @last_cost, @qty_milli, sqlc.narg('receipt_id'), now())
on conflict (business_id, variant_id) do update
set average_cost = excluded.average_cost, last_cost = excluded.last_cost, qty_milli = excluded.qty_milli,
    receipt_id = excluded.receipt_id, updated_at = now();

-- name: VariantCosts :many
select * from purchasing_variant_costs where business_id = @business_id and variant_id = any(@ids::uuid[]);

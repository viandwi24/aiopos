-- Module inventory.purchasing (MOD-07): suppliers. Every query runs inside a tenant transaction.

-- name: InsertSupplier :one
insert into purchase_suppliers (id, business_id, name, contact, phone, address, note, term_days)
values (@id, @business_id, @name, sqlc.narg('contact'), sqlc.narg('phone'), sqlc.narg('address'), sqlc.narg('note'), @term_days)
on conflict (id) do nothing
returning *;

-- name: GetSupplier :one
select * from purchase_suppliers where business_id = @business_id and id = @id;

-- name: ListSuppliers :many
-- With what is still owed to each supplier (open bills) and the part of it past its due date.
select s.*,
       coalesce(b.outstanding, 0)::bigint as outstanding,
       coalesce(b.overdue, 0)::bigint as overdue
from purchase_suppliers s
left join lateral (
    select sum(amount - paid) as outstanding,
           sum(case when due_date < @today::date then amount - paid else 0 end) as overdue
    from supplier_bills
    where business_id = s.business_id and supplier_id = s.id and paid < amount
) b on true
where s.business_id = @business_id
  and (@include_archived::boolean or s.archived_at is null)
order by lower(s.name), s.id;

-- name: UpdateSupplier :one
-- A text field sent empty is cleared; not sent (null) it stays.
update purchase_suppliers
set name = coalesce(sqlc.narg('name')::text, name),
    contact = case when sqlc.narg('contact')::text is null then contact else nullif(btrim(sqlc.narg('contact')::text), '') end,
    phone = case when sqlc.narg('phone')::text is null then phone else nullif(btrim(sqlc.narg('phone')::text), '') end,
    address = case when sqlc.narg('address')::text is null then address else nullif(btrim(sqlc.narg('address')::text), '') end,
    note = case when sqlc.narg('note')::text is null then note else nullif(btrim(sqlc.narg('note')::text), '') end,
    term_days = coalesce(sqlc.narg('term_days')::integer, term_days),
    archived_at = case when sqlc.narg('archived')::boolean is null then archived_at
                       when sqlc.narg('archived')::boolean then coalesce(archived_at, now())
                       else null end,
    updated_at = now()
where business_id = @business_id and id = @id
returning *;

-- name: SupplierOutstanding :one
select coalesce(sum(amount - paid), 0)::bigint from supplier_bills where business_id = @business_id and supplier_id = @supplier_id;

-- name: SupplierOpenOrders :one
select count(*)::bigint from purchase_orders
where business_id = @business_id and supplier_id = @supplier_id and status in ('draft', 'ordered', 'partial');

-- name: SuppliersByNames :many
-- Suppliers whose lower-cased name is one of the given names (import). A live supplier comes before an archived one.
select * from purchase_suppliers
where business_id = @business_id and lower(name) = any(@names::text[])
order by (archived_at is not null), created_at, id;

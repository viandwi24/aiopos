-- Customers and kasbon (CORE-30, CORE-20, docs/specs/customers.md). Every statement runs inside the
-- tenant transaction of the business and still names it: business_id leads every index.

-- name: GetMember :one
-- The member a mutation says acted, and whether they may work in the outlet of the device.
select m.id, m.role, m.status, m.permissions_add, m.permissions_remove,
       (m.all_outlets or exists (
            select 1 from membership_outlets mo
            where mo.membership_id = m.id and mo.outlet_id = @outlet_id)) as outlet_ok
from memberships m
where m.business_id = @business_id and m.id = @id;

-- name: GetCustomer :one
select c.id, c.name, c.phone, c.note, c.address, c.receivable_limit, c.phone_conflict, c.field_at,
       c.created_at, c.updated_at, c.archived_at, c.member_token_set_at,
       coalesce((select sum(r.amount - r.paid_amount) from receivables r
                 where r.business_id = c.business_id and r.customer_id = c.id and r.status = 'open'), 0)::bigint as outstanding,
       coalesce((select count(*) from receivables r
                 where r.business_id = c.business_id and r.customer_id = c.id and r.status = 'open'), 0)::bigint as open_count,
       (select min(r.due_date) from receivables r
        where r.business_id = c.business_id and r.customer_id = c.id and r.status = 'open')::date as next_due_date
from customers c
where c.business_id = @business_id and c.id = @id;

-- name: LockCustomer :one
-- The customer row, locked: a change reads, merges and writes in one transaction.
select id, name, phone, note, receivable_limit, phone_conflict, field_at, archived_at
from customers
where business_id = @business_id and id = @id
for update;

-- name: InsertCustomer :execrows
insert into customers (id, business_id, name, phone, note, receivable_limit, phone_conflict, field_at,
                       created_by, created_at, updated_at)
values (@id, @business_id, @name, @phone, @note, @receivable_limit, @phone_conflict, @field_at,
        @created_by, @created_at, now())
on conflict do nothing;

-- name: UpdateCustomer :exec
update customers
set name = @name, phone = @phone, note = @note, receivable_limit = @receivable_limit,
    phone_conflict = @phone_conflict, field_at = @field_at, archived_at = @archived_at, updated_at = now()
where business_id = @business_id and id = @id;

-- name: SetCustomerAddress :execrows
-- The address is its own write (PAR-19): the admin edits it without touching the merge rules of the
-- other fields, and tablets get it through the change_log row the caller writes in the same transaction.
update customers set address = sqlc.narg(address), updated_at = now()
where business_id = @business_id and id = @id;

-- name: SetMemberToken :execrows
-- Issues a member card (PAR-23): only the SHA-256 of the token is stored. Replacing it voids the card
-- printed before. The caller writes the change_log row so tablets learn the new hash.
update customers set member_token_hash = @token_hash, member_token_set_at = @at, updated_at = now()
where business_id = @business_id and id = @id and archived_at is null;

-- name: PhoneOwner :one
-- Another customer of the business holding this phone (zero rows: it is free).
select id from customers
where business_id = @business_id and phone = @phone and id <> @id
limit 1;

-- name: SearchCustomers :many
-- Admin list: by name (case-insensitive part) or phone digits, name order, keyset after (name, id).
select c.id, c.name, c.phone, c.note, c.receivable_limit, c.phone_conflict, c.created_at, c.updated_at, c.archived_at,
       coalesce((select sum(r.amount - r.paid_amount) from receivables r
                 where r.business_id = c.business_id and r.customer_id = c.id and r.status = 'open'), 0)::bigint as outstanding,
       (select min(r.due_date) from receivables r
        where r.business_id = c.business_id and r.customer_id = c.id and r.status = 'open')::date as next_due_date
from customers c
where c.business_id = @business_id
  and (sqlc.narg(name_part)::text is null
       or lower(c.name) like '%' || sqlc.narg(name_part)::text || '%'
       or (sqlc.narg(phone_part)::text is not null and c.phone like '%' || sqlc.narg(phone_part)::text || '%'))
  and (@include_archived::boolean or c.archived_at is null)
  and (not @with_debt::boolean or exists (
        select 1 from receivables r where r.business_id = c.business_id and r.customer_id = c.id and r.status = 'open'))
  and (not @phone_conflicts::boolean or c.phone_conflict is not null)
  and (sqlc.narg(after_name)::text is null
       or (lower(c.name), c.id) > (sqlc.narg(after_name)::text, @after_id::uuid))
order by lower(c.name), c.id
limit @max_rows;

-- name: DeviceCustomers :many
-- Entity "customer" for a device: every customer of the business that is not archived.
select id, name, phone, note, address, receivable_limit, updated_at, member_token_hash
from customers
where business_id = @business_id and archived_at is null and id > @after
order by id
limit @max_rows;

-- name: DeviceCustomersByID :many
select id, name, phone, note, address, receivable_limit, updated_at, member_token_hash
from customers
where business_id = @business_id and archived_at is null and id = any(@ids::uuid[]);

-- name: CountDeviceCustomers :one
-- How many customers a device would keep without a cap (not archived).
select count(*)::bigint from customers where business_id = @business_id and archived_at is null;

-- name: DeviceCustomersCapped :many
-- Entity "customer" when the business has more customers than a tablet keeps
-- (api.MaxDeviceCustomers, docs/specs/customers.md): every customer with an open kasbon, then the
-- most recently active (last sale or last change, whichever is later) up to the cap.
with ranked as (
    select c.id,
           exists (select 1 from receivables r
                   where r.business_id = c.business_id and r.customer_id = c.id and r.status = 'open') as has_open,
           greatest(c.updated_at, coalesce((select max(o.created_at) from orders o
                                            where o.business_id = c.business_id and o.customer_id = c.id), c.updated_at)) as active_at
    from customers c
    where c.business_id = @business_id and c.archived_at is null
), kept as (
    select id from (
        select id, has_open, row_number() over (order by has_open desc, active_at desc, id desc) as rn from ranked
    ) x
    where has_open or rn <= sqlc.arg('cap')::bigint
)
select c.id, c.name, c.phone, c.note, c.address, c.receivable_limit, c.updated_at, c.member_token_hash
from customers c
join kept k on k.id = c.id
where c.business_id = @business_id and c.id > @after
order by c.id
limit @max_rows;

-- name: DeviceCustomersByIDCapped :many
-- DeviceCustomersByID within the cap: a customer outside it is gone for the device (archive).
with ranked as (
    select c.id,
           exists (select 1 from receivables r
                   where r.business_id = c.business_id and r.customer_id = c.id and r.status = 'open') as has_open,
           greatest(c.updated_at, coalesce((select max(o.created_at) from orders o
                                            where o.business_id = c.business_id and o.customer_id = c.id), c.updated_at)) as active_at
    from customers c
    where c.business_id = @business_id and c.archived_at is null
), kept as (
    select id from (
        select id, has_open, row_number() over (order by has_open desc, active_at desc, id desc) as rn from ranked
    ) x
    where has_open or rn <= sqlc.arg('cap')::bigint
)
select c.id, c.name, c.phone, c.note, c.address, c.receivable_limit, c.updated_at, c.member_token_hash
from customers c
join kept k on k.id = c.id
where c.business_id = @business_id and c.id = any(@ids::uuid[]);

-- name: RecentOrdersOfCustomer :many
select o.id, o.number, o.status, o.total, o.outlet_id, o.closed_at, o.created_at
from orders o
where o.business_id = @business_id and o.customer_id = @customer_id and o.status <> 'open'
order by o.created_at desc, o.id desc
limit @max_rows;

-- name: LockCustomerForCredit :one
-- Locks the customer before its credit is read, so two sales on kasbon for the same customer are
-- judged one after the other (the second sees the first's kasbon). A separate statement: in read
-- committed the credit read that follows takes a fresh snapshot after the lock is granted.
select id from customers where business_id = @business_id and id = @id for update;

-- name: CustomerCredit :one
-- What a kasbon is judged against: the limit and what the customer still owes now.
select c.receivable_limit, c.archived_at,
       coalesce((select sum(r.amount - r.paid_amount) from receivables r
                 where r.business_id = c.business_id and r.customer_id = c.id and r.status = 'open'), 0)::bigint as outstanding
from customers c
where c.business_id = @business_id and c.id = @id;

-- name: InsertReceivable :execrows
insert into receivables (id, business_id, customer_id, order_id, amount, due_date, created_by, approved_by,
                         over_limit, created_at)
values (@id, @business_id, @customer_id, @order_id, @amount, @due_date, @created_by, @approved_by,
        @over_limit, @created_at)
on conflict do nothing;

-- name: GetReceivable :one
select r.id, r.customer_id, c.name as customer_name, r.order_id, o.number as order_number, o.outlet_id,
       r.amount, r.paid_amount, r.due_date, r.status, r.over_limit, r.approved_by, r.created_by, r.created_at,
       r.written_off_by, r.written_off_reason, r.written_off_amount, r.written_off_at, r.updated_at
from receivables r
join customers c on c.business_id = r.business_id and c.id = r.customer_id
join orders o on o.business_id = r.business_id and o.id = r.order_id
where r.business_id = @business_id and r.id = @id;

-- name: LockReceivable :one
select r.id, r.customer_id, r.order_id, o.outlet_id, r.amount, r.paid_amount, r.status
from receivables r
join orders o on o.business_id = r.business_id and o.id = r.order_id
where r.business_id = @business_id and r.id = @id
for update of r;

-- name: AddRepaid :one
-- A repayment: paid_amount grows by the amount, capped at the receivable; an open receivable that
-- is covered becomes paid. Returns the state after.
update receivables
set paid_amount = least(amount, paid_amount + @amount::bigint),
    status = case when status = 'open' and paid_amount + @amount::bigint >= amount then 'paid' else status end,
    updated_at = now()
where business_id = @business_id and id = @id
returning paid_amount, status;

-- name: WriteOffReceivable :execrows
update receivables
set status = 'written_off', written_off_by = @written_off_by, written_off_reason = @reason,
    written_off_amount = amount - paid_amount, written_off_at = now(), updated_at = now()
where business_id = @business_id and id = @id and status = 'open';

-- name: ListReceivables :many
-- Owner list (US-113): by status, customer, due date and outlet of the sale; due date order, keyset
-- after (due_date, id).
select r.id, r.customer_id, c.name as customer_name, r.order_id, o.number as order_number, o.outlet_id,
       r.amount, r.paid_amount, r.due_date, r.status, r.over_limit, r.created_at, r.written_off_amount
from receivables r
join customers c on c.business_id = r.business_id and c.id = r.customer_id
join orders o on o.business_id = r.business_id and o.id = r.order_id
where r.business_id = @business_id
  and (sqlc.narg(status)::text is null or r.status = sqlc.narg(status)::text)
  and (sqlc.narg(customer_id)::uuid is null or r.customer_id = sqlc.narg(customer_id)::uuid)
  and (sqlc.narg(due_on_or_before)::date is null or r.due_date <= sqlc.narg(due_on_or_before)::date)
  and (sqlc.narg(outlet_ids)::uuid[] is null or o.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
  and (sqlc.narg(after_due)::date is null or (r.due_date, r.id) > (sqlc.narg(after_due)::date, @after_id::uuid))
order by r.due_date, r.id
limit @max_rows;

-- name: ReceivablesOfCustomer :many
select r.id, r.order_id, o.number as order_number, o.outlet_id, r.amount, r.paid_amount, r.due_date, r.status,
       r.over_limit, r.created_at, r.written_off_amount
from receivables r
join orders o on o.business_id = r.business_id and o.id = r.order_id
where r.business_id = @business_id and r.customer_id = @customer_id
order by r.created_at desc, r.id desc
limit @max_rows;

-- name: RepaymentsOf :many
select p.id, p.method_code, p.amount, p.tendered, p.change_due, p.reference, p.outlet_id, p.device_id,
       p.shift_id, p.created_by, p.created_at
from payments p
where p.business_id = @business_id and p.receivable_id = @receivable_id and p.status = 'captured'
order by p.created_at, p.id;

-- name: DeviceReceivables :many
-- Entity "receivable" for a device: open receivables of the business (any outlet: a customer may
-- repay anywhere), with the receipt number of the sale.
select r.id, r.customer_id, r.order_id, o.number as order_number, o.outlet_id, r.amount, r.paid_amount,
       r.due_date, r.created_at
from receivables r
join orders o on o.business_id = r.business_id and o.id = r.order_id
where r.business_id = @business_id and r.status = 'open' and r.id > @after
order by r.id
limit @max_rows;

-- name: DeviceReceivablesByID :many
select r.id, r.customer_id, r.order_id, o.number as order_number, o.outlet_id, r.amount, r.paid_amount,
       r.due_date, r.created_at
from receivables r
join orders o on o.business_id = r.business_id and o.id = r.order_id
where r.business_id = @business_id and r.status = 'open' and r.id = any(@ids::uuid[]);

-- name: InsertRepayment :execrows
insert into payments (id, business_id, outlet_id, device_id, shift_id, receivable_id, method_code, amount,
                      tendered, change_due, reference, created_by, created_at, ext)
values (@id, @business_id, @outlet_id, @device_id, @shift_id, @receivable_id, @method_code, @amount,
        @tendered, @change_due, @reference, @created_by, @created_at, @ext)
on conflict do nothing;

-- name: GetPaymentTarget :one
-- An existing payment id: which receivable it repays (a resend in another mutation, or an id clash).
select receivable_id, amount from payments where business_id = @business_id and id = @id;

-- name: GetMethod :one
select code, kind, enabled from payment_methods where business_id = @business_id and code = @code;

-- name: GetShiftOfDevice :one
-- A shift of this device; a repayment links to it when the server already knows it (as sales do).
select id from shifts where business_id = @business_id and id = @id and device_id = @device_id;

-- name: InsertChangeLog :exec
insert into change_log (business_id, outlet_id, entity, entity_id, op)
values (@business_id, null, @entity, @entity_id, @op);

-- name: InsertAuditLog :exec
insert into audit_log (business_id, actor_membership_id, actor_user_id, action, target_type, target_id, data)
values (@business_id, @actor_membership_id, @actor_user_id, @action, @target_type, @target_id, @data);

-- name: BusinessTimezone :one
select timezone from businesses where id = @business_id;

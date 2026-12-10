-- Customer import and export (PAR-04, docs/specs/customers.md). Always inside the tenant transaction.

-- name: InsertCustomerImport :exec
insert into customer_imports (id, business_id, file_name, file_sha256, mode, on_existing, total_rows,
    created_count, updated_count, skipped_count, error_count, created_by)
values (@id, @business_id, @file_name, @file_sha256, @mode, @on_existing, @total_rows,
    @created_count, @updated_count, @skipped_count, @error_count, @created_by);

-- name: CustomersByPhones :many
-- Every customer holding one of these phones, archived ones too (the phone stays taken).
select id, name, phone, note, receivable_limit, field_at, archived_at
from customers
where business_id = @business_id and phone = any(@phones::text[]);

-- name: CustomersWithoutPhoneByNames :many
-- Customers without a phone whose lower-cased name is one of the names: how a row without a phone
-- finds the customer an earlier import made.
select id, name, note, receivable_limit, field_at, archived_at
from customers
where business_id = @business_id and phone is null and lower(name) = any(@names::text[])
order by created_at, id;

-- name: ExportCustomers :many
-- Every customer for the Excel export: no internal columns (field_at, conflicts, who made it).
select c.name, c.phone, c.note, c.receivable_limit, c.archived_at,
       coalesce((select sum(r.amount - r.paid_amount) from receivables r
                 where r.business_id = c.business_id and r.customer_id = c.id and r.status = 'open'), 0)::bigint as outstanding
from customers c
where c.business_id = @business_id and (@include_archived::boolean or c.archived_at is null)
order by lower(c.name), c.id;

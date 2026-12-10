-- Invoice scans of the module inventory.purchasing (PAR-22). Every query is in a tenant transaction and filters by
-- business_id as well as RLS does.

-- name: InsertInvoiceScan :one
insert into purchasing_invoice_scans (
    id, business_id, status, provider, file_name, content_type, storage_key, thumb_key, bytes, thumb_bytes,
    width, height, sha256, supplier_text, invoice_no, invoice_date, result, lines, supplier_id, error, created_by)
values (@id, @business_id, @status, @provider, @file_name, @content_type, @storage_key, @thumb_key, @bytes, @thumb_bytes,
    @width, @height, @sha256, @supplier_text, @invoice_no, @invoice_date, @result, @lines, @supplier_id, @error, @created_by)
on conflict (id) do nothing
returning *;

-- name: GetInvoiceScan :one
select * from purchasing_invoice_scans where business_id = @business_id and id = @id;

-- name: GetInvoiceScanForUpdate :one
select * from purchasing_invoice_scans where business_id = @business_id and id = @id for update;

-- name: ListInvoiceScans :many
select * from purchasing_invoice_scans
where business_id = @business_id and (@status::text = '' or status = @status::text)
order by created_at desc, id desc
limit @row_limit offset @row_offset;

-- name: InvoiceScanBySha :one
-- An earlier scan of the same file, so the owner is warned before making a second purchase from one invoice.
select id from purchasing_invoice_scans
where business_id = @business_id and sha256 = @sha256 and status <> 'discarded'
order by created_at limit 1;

-- name: UpdateInvoiceReview :exec
update purchasing_invoice_scans
-- A scan the reader could not read becomes ready once the owner has typed at least one line.
set supplier_id = @supplier_id, supplier_text = @supplier_text, invoice_no = @invoice_no, invoice_date = @invoice_date,
    lines = @lines::jsonb,
    status = case when status = 'failed' and jsonb_array_length(@lines::jsonb) > 0 then 'ready' else status end,
    error = case when status = 'failed' and jsonb_array_length(@lines::jsonb) > 0 then null else error end,
    updated_at = now()
where business_id = @business_id and id = @id;

-- name: MarkInvoiceConverted :exec
update purchasing_invoice_scans
set status = 'converted', order_id = @order_id, supplier_id = @supplier_id, converted_at = now(), updated_at = now()
where business_id = @business_id and id = @id;

-- name: MarkInvoiceDiscarded :exec
update purchasing_invoice_scans set status = 'discarded', updated_at = now()
where business_id = @business_id and id = @id;

-- name: InvoiceScanBytes :one
-- What the scans of the business take in the object store (counted against the same quota as the product photos).
select coalesce(sum(bytes + thumb_bytes), 0)::bigint from purchasing_invoice_scans where business_id = @business_id;

-- name: InvoiceHintVariants :many
-- The items the mock reader may "recognise" and the suggestion step matches against: live variants whose stock is
-- tracked, so they can go on a purchase order.
select v.id, v.name as variant_name, p.name as product_name
from product_variants v
join products p on p.business_id = v.business_id and p.id = v.product_id
where v.business_id = @business_id and v.archived_at is null and p.archived_at is null and p.track_stock
order by p.name, v.name, v.id
limit 500;

-- Stock import from a spreadsheet (PAR-05, docs/specs/stock.md). Always inside tenant.Tx.

-- The variants a row may name by SKU or barcode, with what the outlet holds now. Archived ones are
-- returned so the row can be refused with a reason.
-- name: ImportVariants :many
select v.id, v.sku, coalesce(v.barcode, '')::text as barcode, p.name as product_name, v.name as variant_name, p.track_stock,
       (v.archived_at is not null or p.archived_at is not null)::boolean as archived,
       coalesce(b.on_hand, 0)::text as on_hand
from product_variants v
join products p on p.business_id = v.business_id and p.id = v.product_id
left join stock_balances b on b.business_id = v.business_id and b.variant_id = v.id and b.outlet_id = @outlet_id
where v.business_id = @business_id and (v.sku = any(@codes::text[]) or v.barcode = any(@codes::text[]));

-- name: LockImportBalances :exec
-- Locks the balance rows of the variants a file names (in id order, so two imports cannot deadlock), so the
-- on-hand read right after it cannot be overtaken by a sale before the difference is written.
select b.variant_id
from stock_balances b
join product_variants v on v.business_id = b.business_id and v.id = b.variant_id
where b.business_id = @business_id and b.outlet_id = @outlet_id
  and (v.sku = any(@codes::text[]) or v.barcode = any(@codes::text[]))
order by b.variant_id
for update of b;

-- name: RecentStockImportSeen :one
-- True when a stock import of the same file (by sha256) for the same outlet was committed in the last 10 minutes.
select exists (
    select 1 from audit_log a
    where a.business_id = @business_id and a.action = @action
      and a.data->>'file_sha256' = @file_sha256::text and a.data->>'outlet_id' = @outlet_id::text
      and a.created_at > now() - interval '10 minutes'
)::boolean as seen;

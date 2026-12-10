-- Stock transfers between outlets (PKG-01, docs/specs/stock.md "Transfer stok antar outlet").
-- The document is mutable while it is a draft; quantities move only through stock_movements.

-- name: LockTransferNumbers :exec
-- Serialises number assignment per business (released at commit).
select pg_advisory_xact_lock(hashtextextended(@business_id::text || ':transfer-number', 0));

-- name: CountTransfers :one
select count(*)::bigint from stock_transfers where business_id = @business_id;

-- name: InsertTransfer :one
-- No row when the id exists already.
insert into stock_transfers (id, business_id, number, from_outlet_id, to_outlet_id, note, created_by, created_at)
values (@id, @business_id, @number, @from_outlet_id, @to_outlet_id, sqlc.narg('note'), sqlc.narg('created_by'), @created_at)
on conflict do nothing
returning id;

-- name: InsertTransferLine :exec
insert into stock_transfer_lines (business_id, transfer_id, variant_id, qty)
values (@business_id, @transfer_id, @variant_id, (sqlc.arg('qty')::text)::numeric);

-- name: DeleteTransferLines :exec
delete from stock_transfer_lines where business_id = @business_id and transfer_id = @transfer_id;

-- name: GetTransferForUpdate :one
select id, number, from_outlet_id, to_outlet_id, status, coalesce(note, '')::text as note
from stock_transfers where business_id = @business_id and id = @id
for update;

-- name: TransferHeaders :many
-- Headers in the shape of the list and the detail. Keyset pagination on (created_at, id).
select t.id, t.number, t.from_outlet_id, fo.name as from_outlet_name, t.to_outlet_id, too.name as to_outlet_name,
       t.status, coalesce(t.note, '')::text as note, t.created_by, coalesce(cm.display_name, '')::text as created_by_name,
       t.created_at, t.sent_at, t.closed_at,
       (select count(*) from stock_transfer_lines l where l.business_id = t.business_id and l.transfer_id = t.id)::bigint as line_count
from stock_transfers t
join outlets fo on fo.business_id = t.business_id and fo.id = t.from_outlet_id
join outlets too on too.business_id = t.business_id and too.id = t.to_outlet_id
left join memberships cm on cm.business_id = t.business_id and cm.id = t.created_by
where t.business_id = @business_id
  and (sqlc.narg('id')::uuid is null or t.id = sqlc.narg('id')::uuid)
  and (sqlc.narg('outlet_ids')::uuid[] is null
       or t.from_outlet_id = any(sqlc.narg('outlet_ids')::uuid[]) or t.to_outlet_id = any(sqlc.narg('outlet_ids')::uuid[]))
  and (sqlc.narg('status')::text is null or t.status = sqlc.narg('status')::text)
  and (sqlc.narg('before_at')::timestamptz is null
       or (t.created_at, t.id) < (sqlc.narg('before_at')::timestamptz, sqlc.narg('before_id')::uuid))
order by t.created_at desc, t.id desc
limit @lim;

-- name: TransferLines :many
select l.variant_id, p.name as product_name, v.name as variant_name, v.sku, l.qty::text as qty, l.received_qty::text as received_qty
from stock_transfer_lines l
join product_variants v on v.business_id = l.business_id and v.id = l.variant_id
join products p on p.business_id = v.business_id and p.id = v.product_id
where l.business_id = @business_id and l.transfer_id = @transfer_id
order by p.name, v.sort, v.name, v.id;

-- name: TransferReceipts :many
select r.id, r.received_at, coalesce(m.display_name, '')::text as received_by_name, r.closed_short, coalesce(r.note, '')::text as note
from stock_transfer_receipts r
left join memberships m on m.business_id = r.business_id and m.id = r.received_by
where r.business_id = @business_id and r.transfer_id = @transfer_id
order by r.received_at, r.id;

-- name: MarkTransferSent :exec
update stock_transfers set status = 'sent', sent_by = sqlc.narg('by'), sent_at = @at
where business_id = @business_id and id = @id and status = 'draft';

-- name: MarkTransferCancelled :exec
update stock_transfers set status = 'cancelled', closed_by = sqlc.narg('by'), closed_at = @at
where business_id = @business_id and id = @id and status = 'draft';

-- name: MarkTransferReceived :exec
update stock_transfers set status = 'received', closed_by = sqlc.narg('by'), closed_at = @at
where business_id = @business_id and id = @id and status = 'sent';

-- name: UpdateTransferNote :exec
update stock_transfers set note = sqlc.narg('note') where business_id = @business_id and id = @id and status = 'draft';

-- name: InsertTransferReceipt :one
-- No row when the receipt id exists already (a resent request).
insert into stock_transfer_receipts (id, business_id, transfer_id, received_by, received_at, closed_short, note)
values (@id, @business_id, @transfer_id, sqlc.narg('received_by'), @received_at, @closed_short, sqlc.narg('note'))
on conflict do nothing
returning id;

-- name: GetTransferReceipt :one
select transfer_id from stock_transfer_receipts where business_id = @business_id and id = @id;

-- name: ReceiveLine :one
-- Adds to the received quantity of a line, never past what was sent. Returns the line's quantities,
-- and no row when the line is unknown or the quantity would pass what was sent.
update stock_transfer_lines
set received_qty = received_qty + (sqlc.arg('qty')::text)::numeric
where business_id = @business_id and transfer_id = @transfer_id and variant_id = @variant_id
  and received_qty + (sqlc.arg('qty')::text)::numeric <= qty
returning qty::text as qty, received_qty::text as received_qty;

-- name: TransferOutstanding :one
-- Lines not fully received yet.
select count(*)::bigint from stock_transfer_lines
where business_id = @business_id and transfer_id = @transfer_id and received_qty < qty;

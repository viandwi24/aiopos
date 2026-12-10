-- Module inventory.purchasing (MOD-07): purchase orders, receipts and the items they name.

-- name: LockNumbers :exec
-- Serialises number assignment per business and kind (released at commit).
select pg_advisory_xact_lock(hashtextextended(@business_id::text || ':purchasing-number:' || @kind::text, 0));

-- name: CountOrders :one
select count(*)::bigint from purchase_orders where business_id = @business_id;

-- name: CountReceipts :one
select count(*)::bigint from purchase_receipts where business_id = @business_id;

-- name: InsertOrder :one
-- No row when the id exists already.
insert into purchase_orders (id, business_id, number, supplier_id, outlet_id, expected_date, note, total, created_by)
values (@id, @business_id, @number, @supplier_id, @outlet_id, sqlc.narg('expected_date'), sqlc.narg('note'), @total, sqlc.narg('created_by'))
on conflict (id) do nothing
returning id;

-- name: GetOrderForUpdate :one
select * from purchase_orders where business_id = @business_id and id = @id for update;

-- name: OrderHeaders :many
select o.*, s.name as supplier_name, ou.name as outlet_name,
       (select count(*) from purchase_order_lines l where l.business_id = o.business_id and l.order_id = o.id)::bigint as line_count
from purchase_orders o
join purchase_suppliers s on s.business_id = o.business_id and s.id = o.supplier_id
join outlets ou on ou.business_id = o.business_id and ou.id = o.outlet_id
where o.business_id = @business_id
  and (@all_outlets::boolean or o.outlet_id = any(@outlets::uuid[]))
  and (sqlc.narg('id')::uuid is null or o.id = sqlc.narg('id')::uuid)
  and (@status::text = '' or o.status = @status::text)
  and (sqlc.narg('supplier_id')::uuid is null or o.supplier_id = sqlc.narg('supplier_id')::uuid)
order by o.created_at desc, o.id desc
limit @row_limit offset @row_offset;

-- name: OrderLines :many
select * from purchase_order_lines where business_id = @business_id and order_id = @order_id order by position, id;

-- name: DeleteOrderLines :exec
delete from purchase_order_lines where business_id = @business_id and order_id = @order_id;

-- name: InsertOrderLine :exec
insert into purchase_order_lines (id, business_id, order_id, position, item_kind, item_id, name, unit, qty, unit_cost)
values (@id, @business_id, @order_id, @position, @item_kind, @item_id, @name, @unit, @qty, @unit_cost);

-- name: UpdateOrderDraft :exec
update purchase_orders
set supplier_id = @supplier_id, outlet_id = @outlet_id, expected_date = sqlc.narg('expected_date'),
    note = sqlc.narg('note'), total = @total, updated_at = now()
where business_id = @business_id and id = @id;

-- name: SetOrderStatus :exec
update purchase_orders
set status = @status,
    ordered_at = case when @status::text = 'ordered' then now() else ordered_at end,
    closed_at = case when @status::text = 'closed' then now() else closed_at end,
    cancelled_at = case when @status::text = 'cancelled' then now() else cancelled_at end,
    updated_at = now()
where business_id = @business_id and id = @id;

-- name: AddReceived :one
-- No row when the line is not on this order or the total would pass what was ordered.
update purchase_order_lines set received = received + @qty
where business_id = @business_id and id = @id and order_id = @order_id and received + @qty <= qty
returning *;

-- name: OrderOutstanding :one
select count(*)::bigint from purchase_order_lines where business_id = @business_id and order_id = @order_id and received < qty;

-- name: OrderReceivedAny :one
select exists (select 1 from purchase_receipts where business_id = @business_id and order_id = @order_id);

-- name: InsertReceipt :one
-- No row when the id exists already.
insert into purchase_receipts (id, business_id, number, order_id, supplier_id, outlet_id, total, cost_updated, note, received_by, received_at)
values (@id, @business_id, @number, @order_id, @supplier_id, @outlet_id, @total, @cost_updated, sqlc.narg('note'), sqlc.narg('received_by'), @received_at)
on conflict (id) do nothing
returning id;

-- name: GetReceipt :one
select * from purchase_receipts where business_id = @business_id and id = @id;

-- name: ReceiptsOfOrder :many
select r.*, b.id as bill_id, b.due_date as bill_due_date
from purchase_receipts r
left join supplier_bills b on b.business_id = r.business_id and b.receipt_id = r.id
where r.business_id = @business_id and r.order_id = @order_id
order by r.received_at, r.id;

-- name: ReceiptLines :many
select * from purchase_receipt_lines where business_id = @business_id and receipt_id = @receipt_id order by id;

-- name: InsertReceiptLine :exec
insert into purchase_receipt_lines (id, business_id, receipt_id, order_line_id, item_kind, item_id, name, qty, unit_cost, line_total)
values (@id, @business_id, @receipt_id, @order_line_id, @item_kind, @item_id, @name, @qty, @unit_cost, @line_total);

-- name: VariantForPurchase :one
select v.id, v.name as variant_name, v.sku, p.name as product_name, p.track_stock,
       (v.archived_at is not null or p.archived_at is not null)::boolean as archived
from product_variants v
join products p on p.business_id = v.business_id and p.id = v.product_id
where v.business_id = @business_id and v.id = @id;

-- name: OutletForPurchase :one
select id, name, (archived_at is not null)::boolean as archived from outlets where business_id = @business_id and id = @id;

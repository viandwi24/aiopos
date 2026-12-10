-- Module fnb.qr_order (MOD-04, db/migrations/0031_fnb_qr_order.sql). Every query runs inside a tenant
-- transaction except FindTableByToken, which runs in tenant.LookupTx with QRToken.

-- name: FindTableByToken :one
-- The lookup policy qr_token_lookup shows the one row of this token, or nothing.
select business_id, table_id, rotated_at from fnb_qr_tables where token = @token;

-- name: GetAccepting :one
select coalesce((select accepting from fnb_qr_settings where business_id = @business_id), true)::bool as accepting;

-- name: GetQrSettings :one
-- The switches of the business, with the defaults of a business that never saved any (PAR-11).
select coalesce(s.accepting, true)::bool as accepting, coalesce(s.token_ttl_hours, 0)::int as token_ttl_hours,
       coalesce(s.pay_mode, 'later')::text as pay_mode, coalesce(s.category_filter, false)::bool as category_filter
from (select 1) d
left join fnb_qr_settings s on s.business_id = @business_id;

-- name: UpsertQrSettings :exec
insert into fnb_qr_settings (business_id, accepting, token_ttl_hours, pay_mode, category_filter, updated_at)
values (@business_id, @accepting, sqlc.narg('token_ttl_hours'), @pay_mode, @category_filter, now())
on conflict (business_id) do update set accepting = excluded.accepting, token_ttl_hours = excluded.token_ttl_hours,
    pay_mode = excluded.pay_mode, category_filter = excluded.category_filter, updated_at = now();

-- name: QrCategoryIDs :many
select category_id from fnb_qr_categories where business_id = @business_id order by category_id;

-- name: ClearQrCategories :exec
delete from fnb_qr_categories where business_id = @business_id;

-- name: AddQrCategory :execrows
-- Only an active category of this business counts.
insert into fnb_qr_categories (business_id, category_id)
select @business_id, c.id from categories c where c.business_id = @business_id and c.id = @category_id and c.archived_at is null
on conflict do nothing;

-- name: AdminQrCategories :many
select id, name from categories where business_id = @business_id and archived_at is null order by sort, lower(name), id;

-- name: AdminQrProducts :many
-- Products for the "Habis" switches: active products with an active variant, and whether they are marked.
select p.id, p.name, p.category_id, (so.product_id is not null)::bool as sold_out
from products p
left join fnb_qr_sold_out so on so.business_id = p.business_id and so.product_id = p.id
where p.business_id = @business_id and p.archived_at is null
  and exists (select 1 from product_variants v where v.business_id = p.business_id and v.product_id = p.id and v.archived_at is null)
order by lower(p.name), p.id;

-- name: GetActiveProduct :one
select id from products where business_id = @business_id and id = @id and archived_at is null;

-- name: MarkSoldOut :execrows
insert into fnb_qr_sold_out (business_id, product_id, marked_by) values (@business_id, @product_id, sqlc.narg('marked_by'))
on conflict do nothing;

-- name: ClearSoldOut :execrows
delete from fnb_qr_sold_out where business_id = @business_id and product_id = @product_id;

-- name: QrQuoteMethod :one
-- The QRIS method a pay-now order is charged with: the first enabled one.
select code from payment_methods where business_id = @business_id and kind = 'qris' and enabled order by sort, code limit 1;

-- name: GetTableInfo :one
-- What the public page shows about the place. Nothing else of the business is read.
select t.id, t.outlet_id, t.name as table_name, o.name as outlet_name, b.name as business_name,
       (t.archived_at is not null or o.archived_at is not null)::bool as gone
from fnb_tables t
join outlets o on o.business_id = t.business_id and o.id = t.outlet_id
join businesses b on b.id = t.business_id
where t.business_id = @business_id and t.id = @table_id;

-- name: MenuCategories :many
-- With "kategori terpilih" on, only the chosen categories (PAR-11).
select c.id, c.name from categories c
where c.business_id = @business_id and c.archived_at is null
  and (not @category_filter::bool or exists (select 1 from fnb_qr_categories q where q.business_id = c.business_id and q.category_id = c.id))
order by c.sort, lower(c.name), c.id;

-- name: MenuProducts :many
-- Not the products marked "Habis"; with "kategori terpilih" on, only those of the chosen categories (PAR-11).
select p.id, p.name, p.category_id, p.tax_exempt from products p
where p.business_id = @business_id and p.archived_at is null
  and not exists (select 1 from fnb_qr_sold_out so where so.business_id = p.business_id and so.product_id = p.id)
  and (not @category_filter::bool
       or (p.category_id is not null and exists (select 1 from fnb_qr_categories q where q.business_id = p.business_id and q.category_id = p.category_id)))
order by lower(p.name), p.id;

-- name: MenuVariants :many
-- Price and name only: no cost, no sku, no stock (nothing a guest must not see).
-- The price is the outlet's own when it has one (PKG-01, variant_outlet_prices), else the catalog's, as the till does.
select v.id, v.product_id, v.name, coalesce(op.price, v.price)::bigint as price
from product_variants v
join products p on p.business_id = v.business_id and p.id = v.product_id
left join variant_outlet_prices op on op.business_id = v.business_id and op.variant_id = v.id and op.outlet_id = @outlet_id
where v.business_id = @business_id and v.archived_at is null and p.archived_at is null
order by v.product_id, v.sort, lower(v.name), v.id;

-- name: MenuGroups :many
select pg.product_id, g.id, g.name, g.min_select::int as min_select, g.max_select::int as max_select
from product_modifier_groups pg
join modifier_groups g on g.business_id = pg.business_id and g.id = pg.group_id
where pg.business_id = @business_id and g.archived_at is null
order by pg.product_id, pg.sort, g.sort, g.id;

-- name: MenuModifiers :many
select m.id, m.group_id, m.name, m.price_delta
from modifiers m
join modifier_groups g on g.business_id = m.business_id and g.id = m.group_id
where m.business_id = @business_id and m.archived_at is null and g.archived_at is null
order by m.group_id, m.sort, lower(m.name), m.id;

-- name: VariantsForOrder :many
-- The outlet's own price when it has one (PKG-01), as the till and the menu do.
select v.id, v.name as variant_name, coalesce(op.price, v.price)::bigint as price, v.product_id, p.name as product_name, p.category_id, p.tax_exempt, p.fee_flag,
       (v.archived_at is not null or p.archived_at is not null)::bool as gone,
       -- Marked "Habis", or outside the chosen categories: not on the QR menu, so not orderable from it (PAR-11).
       (exists (select 1 from fnb_qr_sold_out so where so.business_id = p.business_id and so.product_id = p.id)
        or (coalesce((select s.category_filter from fnb_qr_settings s where s.business_id = p.business_id), false)
            and (p.category_id is null or not exists (select 1 from fnb_qr_categories q where q.business_id = p.business_id and q.category_id = p.category_id))))::bool as hidden
from product_variants v
join products p on p.business_id = v.business_id and p.id = v.product_id
left join variant_outlet_prices op on op.business_id = v.business_id and op.variant_id = v.id and op.outlet_id = @outlet_id
where v.business_id = @business_id and v.id = any(@ids::uuid[]);

-- name: GroupsOfProducts :many
select pg.product_id, g.id, g.name, g.min_select::int as min_select, g.max_select::int as max_select
from product_modifier_groups pg
join modifier_groups g on g.business_id = pg.business_id and g.id = pg.group_id
where pg.business_id = @business_id and g.archived_at is null and pg.product_id = any(@product_ids::uuid[]);

-- name: ModifiersOfGroups :many
select id, group_id, name, price_delta from modifiers
where business_id = @business_id and archived_at is null and group_id = any(@group_ids::uuid[]);

-- name: LockQrTable :exec
-- Serialises the submits of one table: the count of waiting requests below must not race (READ COMMITTED).
select 1 from fnb_qr_tables where business_id = @business_id and table_id = @table_id for update;

-- name: CountPendingOfTable :one
-- Requests of this table still waiting (and not older than the window): the cap against a flood.
select count(*)::bigint from fnb_qr_orders
where business_id = @business_id and table_id = @table_id and status = 'pending' and created_at > @since;

-- name: GetQrOrder :one
select id, outlet_id, table_id, status, customer_name, note, subtotal, order_id, reject_reason, created_at,
       pay_mode, payment_status, total, service_charge, tax, rounding, bill_id, intent_id
from fnb_qr_orders where business_id = @business_id and id = @id;

-- name: LockQrOrder :one
select id, outlet_id, table_id, status, order_id, pay_mode, payment_status, bill_id from fnb_qr_orders
where business_id = @business_id and id = @id for update;

-- name: InsertQrOrder :execrows
insert into fnb_qr_orders (id, business_id, outlet_id, table_id, customer_name, note, subtotal, pay_mode, payment_status, total,
                           service_charge, tax, rounding, bill_id, intent_id, pay_pricing)
values (@id, @business_id, @outlet_id, @table_id, sqlc.narg('customer_name'), sqlc.narg('note'), @subtotal,
        @pay_mode, @payment_status, sqlc.narg('total'), @service_charge, @tax, @rounding, sqlc.narg('bill_id'), sqlc.narg('intent_id'), sqlc.narg('pay_pricing'))
on conflict (id) do nothing;

-- name: MarkQrPaid :execrows
-- The provider captured the charge: the request is now shown to the till.
update fnb_qr_orders set payment_status = 'paid'
where business_id = @business_id and id = @id and status = 'pending' and payment_status = 'awaiting';

-- name: FailQrPayment :execrows
-- The charge expired, failed or was cancelled: the request ends, the guest orders again.
update fnb_qr_orders set status = 'rejected', decided_at = now(), reject_reason = @reason
where business_id = @business_id and id = @id and status = 'pending' and payment_status = 'awaiting';

-- name: InsertKioskOrder :execrows
-- A kiosk order (PKG-02): no table, the device that sent it and the number the kiosk showed the customer.
insert into fnb_qr_orders (id, business_id, outlet_id, source, kiosk_device_id, kiosk_label, customer_name, note, subtotal)
values (@id, @business_id, @outlet_id, 'kiosk', @kiosk_device_id, sqlc.narg('kiosk_label'), sqlc.narg('customer_name'), sqlc.narg('note'), @subtotal)
on conflict (id) do nothing;

-- name: CountPendingOfKiosk :one
select count(*)::bigint from fnb_qr_orders
where business_id = @business_id and kiosk_device_id = @kiosk_device_id and status = 'pending' and source = 'kiosk' and created_at > @since;

-- name: KioskOrderOwner :one
-- Who sent the order with this id: a resend by the same kiosk is one order; another kiosk's id is a clash.
select kiosk_device_id from fnb_qr_orders where business_id = @business_id and id = @id;

-- name: CountRecentOfKiosk :one
-- Every order this kiosk sent since a moment ago, whatever happened to it: the rate limit of one kiosk.
select count(*)::bigint from fnb_qr_orders
where business_id = @business_id and kiosk_device_id = @kiosk_device_id and source = 'kiosk' and created_at > @since;

-- name: InsertQrLine :exec
insert into fnb_qr_order_lines (id, business_id, qr_order_id, line_no, variant_id, product_id, product_name, variant_name,
                                category_id, qty, unit_price, modifiers, modifiers_total, gross, tax_exempt, note)
values (@id, @business_id, @qr_order_id, @line_no, @variant_id, @product_id, @product_name, @variant_name,
        sqlc.narg('category_id'), @qty, @unit_price, @modifiers, @modifiers_total, @gross, @tax_exempt, sqlc.narg('note'));

-- name: QrOrderLines :many
-- fee_flag is the product's flag now (read, not stored): the bill of the till then charges the flagged fees (PAR-16).
select l.id, l.qr_order_id, l.line_no, l.variant_id, l.product_id, l.product_name, l.variant_name, l.category_id, l.qty, l.unit_price,
       l.modifiers, l.modifiers_total, l.gross, l.tax_exempt, l.note, coalesce(p.fee_flag, false)::bool as fee_flag
from fnb_qr_order_lines l
left join products p on p.business_id = l.business_id and p.id = l.product_id
where l.business_id = @business_id and l.qr_order_id = any(@ids::uuid[])
order by l.qr_order_id, l.line_no, l.id;

-- name: ReadQrOrders :many
-- The requests of a device's outlet by id (any status; the reader sends only the pending ones).
select o.id, o.outlet_id, o.table_id, coalesce(t.name, 'Kiosk ' || coalesce(o.kiosk_label, ''))::text as table_name, o.status, o.customer_name, o.note, o.subtotal, o.created_at,
       o.pay_mode, o.payment_status, o.total, o.bill_id, o.intent_id, o.pay_pricing,
       coalesce((select pi.method_code from payment_intents pi where pi.business_id = o.business_id and pi.id = o.intent_id), '')::text as pay_method_code
from fnb_qr_orders o left join fnb_tables t on t.business_id = o.business_id and t.id = o.table_id
where o.business_id = @business_id and o.outlet_id = @outlet_id and o.id = any(@ids::uuid[]);

-- name: SnapshotQrOrders :many
select o.id, o.outlet_id, o.table_id, coalesce(t.name, 'Kiosk ' || coalesce(o.kiosk_label, ''))::text as table_name, o.status, o.customer_name, o.note, o.subtotal, o.created_at,
       o.pay_mode, o.payment_status, o.total, o.bill_id, o.intent_id, o.pay_pricing,
       coalesce((select pi.method_code from payment_intents pi where pi.business_id = o.business_id and pi.id = o.intent_id), '')::text as pay_method_code
from fnb_qr_orders o left join fnb_tables t on t.business_id = o.business_id and t.id = o.table_id
where o.business_id = @business_id and o.outlet_id = @outlet_id and o.status = 'pending' and o.id > @after
  and (o.pay_mode = 'later' or o.payment_status = 'paid')
order by o.id
limit @max_rows;

-- name: ResolveQrOrder :execrows
update fnb_qr_orders
set status = @status, order_id = sqlc.narg('order_id'), decided_by = @decided_by, decided_at = now(),
    reject_reason = sqlc.narg('reject_reason')
where business_id = @business_id and id = @id and status = 'pending';

-- name: ListQrTables :many
-- Admin: the tables of the outlets with their QR token (null until first asked) and requests waiting.
select t.id as table_id, t.outlet_id, t.name, a.name as area_name, q.token, q.rotated_at,
       (select count(*) from fnb_qr_orders o
        where o.business_id = t.business_id and o.table_id = t.id and o.status = 'pending' and o.created_at > @since)::bigint as pending
from fnb_tables t
left join fnb_areas a on a.business_id = t.business_id and a.id = t.area_id
left join fnb_qr_tables q on q.business_id = t.business_id and q.table_id = t.id
where t.business_id = @business_id and t.archived_at is null
  and (sqlc.narg('outlet_id')::uuid is null or t.outlet_id = sqlc.narg('outlet_id')::uuid)
order by t.outlet_id, t.sort, lower(t.name), t.id;

-- name: EnsureQrTable :execrows
insert into fnb_qr_tables (id, business_id, table_id, token) values (@id, @business_id, @table_id, @token)
on conflict (business_id, table_id) do nothing;

-- name: RotateQrTable :execrows
update fnb_qr_tables set token = @token, rotated_at = now() where business_id = @business_id and table_id = @table_id;

-- name: GetTable :one
select id, outlet_id, archived_at from fnb_tables where business_id = @business_id and id = @id;

-- name: LockOrder :one
select id, outlet_id, status from orders where business_id = @business_id and id = @id for update;

-- name: GetMember :one
select m.id, m.role, m.status, m.permissions_add, m.permissions_remove,
       (m.all_outlets or exists (
            select 1 from membership_outlets mo
            where mo.membership_id = m.id and mo.outlet_id = @outlet_id)) as outlet_ok
from memberships m
where m.business_id = @business_id and m.id = @id;

-- name: InsertChangeLog :exec
insert into change_log (business_id, outlet_id, entity, entity_id, op)
values (@business_id, @outlet_id, @entity, @entity_id, @op);

-- name: GetQrTable :one
select id, table_id, token, rotated_at from fnb_qr_tables where business_id = @business_id and table_id = @table_id;

-- name: ListAwaitingPay :many
-- Pay-now requests still waiting for their money (not older than the window), oldest first: reconciled when a guest asks.
select id, outlet_id, total, intent_id from fnb_qr_orders
where business_id = @business_id and status = 'pending' and payment_status = 'awaiting' and created_at > @since
order by created_at, id
limit 10;

-- name: QrOrderByIntent :one
-- The pay-now request a payment intent belongs to (the intent events of core/payments name only the intent).
select id, outlet_id, total, status, payment_status from fnb_qr_orders
where business_id = @business_id and intent_id = @intent_id;

-- name: CountPayInFlightOfTable :one
-- Pay-now requests of this table whose guest is paying or has paid and the till has not decided yet: their status page
-- needs the table's token, so it must not be rotated under them.
select count(*)::bigint from fnb_qr_orders
where business_id = @business_id and table_id = @table_id and status = 'pending' and pay_mode = 'now'
  and payment_status in ('awaiting', 'paid') and created_at > @since;

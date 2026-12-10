-- Module sales.storefront (PAR-18, db/migrations/0055_storefront.sql and 0056_storefront_shipping.sql). Every query runs
-- inside a tenant transaction except the three Find* lookups, which run in tenant.LookupTx.

-- name: FindStoreBySlug :one
-- The lookup policy storefront_slug_lookup shows the one row of this slug, or nothing.
select business_id, enabled from storefront_settings where slug = @slug;

-- name: FindOrderByTokenHash :one
-- The lookup policy storefront_order_token_lookup shows the one row of this token hash, or nothing.
select business_id, id from storefront_orders where token_hash = @token_hash;

-- name: FindShipmentByRef :one
-- The lookup policy storefront_shipment_lookup shows the one row of this reference, or nothing.
select business_id, id, order_id from storefront_shipments where provider_ref = @provider_ref;

-- name: GetSettings :one
select business_id, slug, outlet_id, enabled, accepting, store_name, tagline, description, opens_text, pay_qris, pay_transfer,
       pay_cod, transfer_info, ship_pickup, ship_courier, ship_own, origin_city, link_title, link_bio, updated_at, latitude, longitude
from storefront_settings where business_id = @business_id;

-- name: UpsertSettings :exec
insert into storefront_settings (business_id, slug, outlet_id, enabled, accepting, store_name, tagline, description, opens_text,
    pay_qris, pay_transfer, pay_cod, transfer_info, ship_pickup, ship_courier, ship_own, origin_city, link_title, link_bio, latitude, longitude, updated_at)
values (@business_id, @slug, @outlet_id, @enabled, @accepting, sqlc.narg('store_name'), sqlc.narg('tagline'), sqlc.narg('description'),
    sqlc.narg('opens_text'), @pay_qris, @pay_transfer, @pay_cod, sqlc.narg('transfer_info'), @ship_pickup, @ship_courier, @ship_own,
    sqlc.narg('origin_city'), sqlc.narg('link_title'), sqlc.narg('link_bio'), sqlc.narg('latitude'), sqlc.narg('longitude'), now())
on conflict (business_id) do update set slug = excluded.slug, outlet_id = excluded.outlet_id, enabled = excluded.enabled,
    accepting = excluded.accepting, store_name = excluded.store_name, tagline = excluded.tagline, description = excluded.description,
    opens_text = excluded.opens_text, pay_qris = excluded.pay_qris, pay_transfer = excluded.pay_transfer, pay_cod = excluded.pay_cod,
    transfer_info = excluded.transfer_info, ship_pickup = excluded.ship_pickup, ship_courier = excluded.ship_courier,
    ship_own = excluded.ship_own, origin_city = excluded.origin_city, link_title = excluded.link_title, link_bio = excluded.link_bio,
    latitude = excluded.latitude, longitude = excluded.longitude, updated_at = now();

-- name: SlugTaken :one
select exists (select 1 from storefront_settings where slug = @slug and business_id <> @business_id)::bool as taken;

-- name: GetShopInfo :one
-- What the public page shows about the place. Nothing else of the business is read.
select b.name as business_name, o.name as outlet_name, (o.archived_at is not null)::bool as gone
from businesses b
join outlets o on o.business_id = b.id and o.id = @outlet_id
where b.id = @business_id;

-- name: ListCatalogProducts :many
-- The listed products (not archived), with photo and what the owner wrote. Not available to a guest when archived.
select sp.product_id, p.name, p.category_id, p.image_file_id, sp.description, sp.weight_g, sp.sort
from storefront_products sp
join products p on p.business_id = sp.business_id and p.id = sp.product_id
where sp.business_id = @business_id and p.archived_at is null
order by sp.sort, lower(p.name), sp.product_id;

-- name: ListCatalogVariants :many
-- Price and name, and whether it can be ordered now: a product that tracks stock with nothing left (on hand less what other
-- online orders hold) is sold out.
select v.id, v.product_id, v.name, coalesce(op.price, v.price)::bigint as price,
       (case when p.kind = 'item' and p.track_stock
             then coalesce((select sb.on_hand from stock_balances sb where sb.business_id = v.business_id and sb.outlet_id = @outlet_id and sb.variant_id = v.id), 0)
                  - coalesce((select sum(h.qty) from storefront_stock_holds h
                     join storefront_orders so on so.business_id = h.business_id and so.id = h.order_id
                     where h.business_id = v.business_id and h.outlet_id = @outlet_id and h.variant_id = v.id and h.released_at is null
                       and (h.expires_at is null or h.expires_at > @now::timestamptz)
                       and not exists (select 1 from orders b where b.business_id = so.business_id and b.id = so.bill_id and b.status <> 'open'
                         and (b.status = 'voided'
                              or exists (select 1 from stock_movements m where m.business_id = b.business_id and m.ref_type = 'order' and m.ref_id = b.id and m.variant_id = h.variant_id)
                              or not exists (select 1 from order_lines l where l.business_id = b.business_id and l.order_id = b.id and l.variant_id = h.variant_id and l.status = 'active')))), 0) > 0
             else true end)::bool as in_stock
from product_variants v
join products p on p.business_id = v.business_id and p.id = v.product_id
join storefront_products sp on sp.business_id = v.business_id and sp.product_id = v.product_id
left join variant_outlet_prices op on op.business_id = v.business_id and op.variant_id = v.id and op.outlet_id = @outlet_id
where v.business_id = @business_id and v.archived_at is null and p.archived_at is null
order by v.product_id, v.sort, lower(v.name), v.id;

-- name: ListCatalogCategories :many
select c.id, c.name from categories c
where c.business_id = @business_id and c.archived_at is null
  and exists (select 1 from storefront_products sp join products p on p.business_id = sp.business_id and p.id = sp.product_id
              where sp.business_id = c.business_id and p.category_id = c.id and p.archived_at is null)
order by c.sort, lower(c.name), c.id;

-- name: VariantsForOrder :many
-- Only listed products can be ordered. in_stock as in ListCatalogVariants; on_hand (net of the holds of other orders) lets a
-- quantity be checked.
select v.id, v.name as variant_name, coalesce(op.price, v.price)::bigint as price, v.product_id, p.name as product_name,
       p.category_id, p.tax_exempt, p.fee_flag,
       (v.archived_at is not null or p.archived_at is not null)::bool as gone,
       (case when p.kind = 'item' and p.track_stock
             then floor(coalesce((select sb.on_hand from stock_balances sb where sb.business_id = v.business_id and sb.outlet_id = @outlet_id and sb.variant_id = v.id), 0)
                        - coalesce((select sum(h.qty) from storefront_stock_holds h
                     join storefront_orders so on so.business_id = h.business_id and so.id = h.order_id
                     where h.business_id = v.business_id and h.outlet_id = @outlet_id and h.variant_id = v.id and h.released_at is null
                       and (h.expires_at is null or h.expires_at > @now::timestamptz)
                       and not exists (select 1 from orders b where b.business_id = so.business_id and b.id = so.bill_id and b.status <> 'open'
                         and (b.status = 'voided'
                              or exists (select 1 from stock_movements m where m.business_id = b.business_id and m.ref_type = 'order' and m.ref_id = b.id and m.variant_id = h.variant_id)
                              or not exists (select 1 from order_lines l where l.business_id = b.business_id and l.order_id = b.id and l.variant_id = h.variant_id and l.status = 'active')))), 0))
             else 1000000 end)::bigint as on_hand,
       coalesce(sp.weight_g, 0)::int as weight_g
from product_variants v
join products p on p.business_id = v.business_id and p.id = v.product_id
join storefront_products sp on sp.business_id = v.business_id and sp.product_id = v.product_id
left join variant_outlet_prices op on op.business_id = v.business_id and op.variant_id = v.id and op.outlet_id = @outlet_id
where v.business_id = @business_id and v.id = any(@ids::uuid[]);

-- name: StockLeft :many
-- What can still be held per variant at the outlet: on hand less the unreleased, unexpired holds of other orders whose
-- stock the core has not taken yet (a closed bill keeps its hold until the sale movement exists). Untracked variants are
-- not limited. Components of a bundle need not be listed in the shop, so there is no storefront join.
select v.id, p.name as product_name, (v.archived_at is not null or p.archived_at is not null)::bool as gone,
       (case when p.kind = 'item' and p.track_stock
             then floor(coalesce((select sb.on_hand from stock_balances sb where sb.business_id = v.business_id and sb.outlet_id = @outlet_id and sb.variant_id = v.id), 0)
                        - coalesce((select sum(h.qty) from storefront_stock_holds h
                     join storefront_orders so on so.business_id = h.business_id and so.id = h.order_id
                     where h.business_id = v.business_id and h.outlet_id = @outlet_id and h.variant_id = v.id and h.released_at is null
                       and (h.expires_at is null or h.expires_at > @now::timestamptz)
                       and not exists (select 1 from orders b where b.business_id = so.business_id and b.id = so.bill_id and b.status <> 'open'
                         and (b.status = 'voided'
                              or exists (select 1 from stock_movements m where m.business_id = b.business_id and m.ref_type = 'order' and m.ref_id = b.id and m.variant_id = h.variant_id)
                              or not exists (select 1 from order_lines l where l.business_id = b.business_id and l.order_id = b.id and l.variant_id = h.variant_id and l.status = 'active')))), 0))
             else 1000000 end)::bigint as on_hand
from product_variants v
join products p on p.business_id = v.business_id and p.id = v.product_id
where v.business_id = @business_id and v.id = any(@ids::uuid[]);

-- name: QuoteMethod :one
-- The QRIS method an online payment is charged with: the first enabled one.
select code from payment_methods where business_id = @business_id and kind = 'qris' and enabled order by sort, code limit 1;

-- name: ListAdminProducts :many
-- Every product of the business with whether it is listed, for the picker of the owner.
select p.id as product_id, p.name, p.category_id, (sp.product_id is not null)::bool as listed,
       coalesce(sp.description, '')::text as description, coalesce(sp.weight_g, 0)::int as weight_g,
       coalesce((select min(v.price) from product_variants v where v.business_id = p.business_id and v.product_id = p.id and v.archived_at is null), 0)::bigint as price
from products p
left join storefront_products sp on sp.business_id = p.business_id and sp.product_id = p.id
where p.business_id = @business_id and p.archived_at is null
order by lower(p.name), p.id;

-- name: ProductExists :one
select exists (select 1 from products where business_id = @business_id and id = @id and archived_at is null)::bool as ok;

-- name: UpsertCatalogProduct :exec
insert into storefront_products (business_id, product_id, description, weight_g, sort)
values (@business_id, @product_id, sqlc.narg('description'), @weight_g, @sort)
on conflict (business_id, product_id) do update set description = excluded.description, weight_g = excluded.weight_g, sort = excluded.sort;

-- name: DeleteCatalogProduct :exec
-- A plain link row (which products the owner shows), not a fact: unlisting removes it.
delete from storefront_products where business_id = @business_id and product_id = @product_id;

-- name: ListRates :many
select id, city, fee, eta_days from storefront_rates where business_id = @business_id and archived_at is null order by lower(city), id;

-- name: FindRateByCity :one
select id, city, fee, eta_days from storefront_rates
where business_id = @business_id and archived_at is null and lower(city) = lower(@city);

-- name: InsertRate :exec
insert into storefront_rates (id, business_id, city, fee, eta_days) values (@id, @business_id, @city, @fee, sqlc.narg('eta_days'));

-- name: UpdateRate :execrows
update storefront_rates set city = @city, fee = @fee, eta_days = sqlc.narg('eta_days')
where business_id = @business_id and id = @id and archived_at is null;

-- name: ArchiveRate :execrows
update storefront_rates set archived_at = now() where business_id = @business_id and id = @id and archived_at is null;

-- name: InsertOrder :execrows
-- A repeat of the same id is a no-op (0 rows): the caller then reads the existing order.
insert into storefront_orders (id, business_id, outlet_id, code, token_hash, fulfillment, pay_method, payment_status, goods_total,
    shipping_fee, total, bill_id, intent_id, note, pricing)
values (@id, @business_id, @outlet_id, @code, @token_hash, @fulfillment, @pay_method, @payment_status, @goods_total,
    @shipping_fee, @total, @bill_id, sqlc.narg('intent_id'), sqlc.narg('note'), sqlc.narg('pricing'))
on conflict (id) do nothing;

-- name: InsertOrderLine :exec
insert into storefront_order_lines (id, business_id, order_id, line_no, variant_id, product_id, product_name, variant_name,
    category_id, qty, unit_price, gross, tax_exempt)
values (@id, @business_id, @order_id, @line_no, @variant_id, @product_id, @product_name, @variant_name, @category_id, @qty,
    @unit_price, @gross, @tax_exempt);

-- name: InsertBuyer :exec
insert into storefront_buyers (business_id, order_id, recipient, phone, address, city)
values (@business_id, @order_id, @recipient, sqlc.narg('phone'), sqlc.narg('address'), sqlc.narg('city'));

-- name: InsertEvent :exec
insert into storefront_order_events (id, business_id, order_id, kind, from_status, to_status, note, actor_id)
values (@id, @business_id, @order_id, @kind, sqlc.narg('from_status'), sqlc.narg('to_status'), sqlc.narg('note'), sqlc.narg('actor_id'));

-- name: GetOrder :one
select id, outlet_id, code, token_hash, status, fulfillment, pay_method, payment_status, goods_total, shipping_fee, total,
       bill_id, intent_id, order_id, proof_note, note, created_at, status_at
from storefront_orders where business_id = @business_id and id = @id;

-- name: LockOrder :one
select id, outlet_id, code, status, fulfillment, pay_method, payment_status, goods_total, shipping_fee, total, bill_id, intent_id,
       order_id, created_at
from storefront_orders where business_id = @business_id and id = @id for update;

-- name: OrderLines :many
-- fee_flag is the product's flag now (read, not stored): the bill of the till then charges the flagged fees (PAR-16).
select l.id, l.order_id, l.line_no, l.variant_id, l.product_id, l.product_name, l.variant_name, l.category_id, l.qty, l.unit_price, l.gross, l.tax_exempt,
       coalesce(p.fee_flag, false)::bool as fee_flag
from storefront_order_lines l
left join products p on p.business_id = l.business_id and p.id = l.product_id
where l.business_id = @business_id and l.order_id = any(@ids::uuid[]) order by l.order_id, l.line_no;

-- name: OrderEvents :many
select id, kind, from_status, to_status, note, created_at from storefront_order_events
where business_id = @business_id and order_id = @order_id order by created_at, id;

-- name: GetBuyer :one
select recipient, phone, address, city, anonymized_at from storefront_buyers where business_id = @business_id and order_id = @order_id;

-- name: ListOrders :many
-- Newest first; status '' lists every status. Cursor is the id of the last row of the previous page (UUIDv7 order).
select o.id, o.code, o.status, o.fulfillment, o.pay_method, o.payment_status, o.goods_total, o.shipping_fee, o.total,
       o.order_id, o.created_at, o.status_at, coalesce(b.recipient, '')::text as recipient,
       (select count(*) from storefront_order_lines l where l.business_id = o.business_id and l.order_id = o.id)::int as lines
from storefront_orders o
left join storefront_buyers b on b.business_id = o.business_id and b.order_id = o.id
where o.business_id = @business_id and (@status::text = '' or o.status = @status) and (@after::uuid = '00000000-0000-0000-0000-000000000000'::uuid or o.id < @after)
order by o.id desc
limit @max_rows;

-- name: SetOrderStatus :execrows
update storefront_orders set status = @status, status_at = now() where business_id = @business_id and id = @id and status = @from_status;

-- name: SetOrderPayment :execrows
update storefront_orders set payment_status = @payment_status, proof_note = coalesce(sqlc.narg('proof_note'), proof_note)
where business_id = @business_id and id = @id;

-- name: LinkOrderToBill :execrows
update storefront_orders set order_id = @order_id where business_id = @business_id and id = @id and order_id is null;

-- name: CountOrdersByStatus :many
select status, count(*)::int as n from storefront_orders where business_id = @business_id group by status;

-- name: ListAwaitingPay :many
-- QRIS orders still waiting for their money (not older than the window): reconciled when the buyer or the owner looks.
select id, outlet_id, total, goods_total, intent_id from storefront_orders
where business_id = @business_id and status = 'awaiting_payment' and payment_status = 'awaiting' and pay_method = 'qris' and created_at > @since
order by created_at, id limit 10;

-- name: AnonymizeDue :many
-- Buyers of orders that ended (completed, cancelled or returned) more than the retention ago: blank the personal data.
update storefront_buyers b
set recipient = 'Pembeli', phone = null, address = null, city = null, anonymized_at = now()
from storefront_orders o
where b.business_id = @business_id and o.business_id = b.business_id and o.id = b.order_id and b.anonymized_at is null
  and o.status in ('completed', 'cancelled', 'returned') and o.status_at < @before
returning b.order_id;

-- name: InsertShipment :exec
insert into storefront_shipments (id, business_id, order_id, kind, provider_code, courier_name, service, fee, sample, weight_g, tracking_no, provider_ref)
values (@id, @business_id, @order_id, @kind, sqlc.narg('provider_code'), @courier_name, @service, @fee, @sample, @weight_g,
    sqlc.narg('tracking_no'), sqlc.narg('provider_ref'));

-- name: GetShipmentByOrder :one
select id, order_id, kind, provider_code, courier_name, service, fee, sample, weight_g, tracking_no, provider_ref, status, created_at, updated_at
from storefront_shipments where business_id = @business_id and order_id = @order_id;

-- name: LockShipment :one
select id, order_id, kind, provider_code, status, tracking_no from storefront_shipments where business_id = @business_id and id = @id for update;

-- name: SetShipmentStatus :execrows
update storefront_shipments set status = @status, updated_at = now() where business_id = @business_id and id = @id;

-- name: SetShipmentTracking :execrows
update storefront_shipments set tracking_no = @tracking_no, updated_at = now() where business_id = @business_id and id = @id;

-- name: InsertShipmentEvent :execrows
insert into storefront_shipment_events (id, business_id, shipment_id, event_id, status, note, occurred_at)
values (@id, @business_id, @shipment_id, @event_id, @status, sqlc.narg('note'), @occurred_at)
on conflict (business_id, shipment_id, event_id) do nothing;

-- name: ShipmentEvents :many
select event_id, status, note, occurred_at from storefront_shipment_events
where business_id = @business_id and shipment_id = @shipment_id order by occurred_at, id;

-- name: ListLinks :many
select id, kind, label, url, enabled, sort, clicks from storefront_links
where business_id = @business_id and archived_at is null order by sort, created_at, id;

-- name: InsertLink :exec
insert into storefront_links (id, business_id, kind, label, url, enabled, sort) values (@id, @business_id, @kind, @label, @url, @enabled, @sort);

-- name: UpdateLink :execrows
update storefront_links set kind = @kind, label = @label, url = @url, enabled = @enabled, sort = @sort
where business_id = @business_id and id = @id and archived_at is null;

-- name: ArchiveLink :execrows
update storefront_links set archived_at = now() where business_id = @business_id and id = @id and archived_at is null;

-- name: CountLink :execrows
update storefront_links set clicks = clicks + 1 where business_id = @business_id and id = @id and archived_at is null and enabled;

-- name: CountLinks :one
select count(*)::int as n from storefront_links where business_id = @business_id and archived_at is null;

-- name: ReadSyncOrders :many
-- The confirmed orders of a device's outlet that no cashier bill was made from yet, by id. No buyer data.
select o.id, o.outlet_id, o.code, o.status, o.fulfillment, o.pay_method, o.payment_status, o.goods_total, o.shipping_fee, o.total, o.bill_id, o.intent_id,
       o.order_id, o.created_at, o.pricing,
       coalesce((select pi.method_code from payment_intents pi where pi.business_id = o.business_id and pi.id = o.intent_id), '')::text as intent_method
from storefront_orders o
where o.business_id = @business_id and o.outlet_id = @outlet_id and o.id = any(@ids::uuid[]);

-- name: SnapshotSyncOrders :many
select o.id, o.outlet_id, o.code, o.status, o.fulfillment, o.pay_method, o.payment_status, o.goods_total, o.shipping_fee, o.total, o.bill_id, o.intent_id,
       o.order_id, o.created_at, o.pricing,
       coalesce((select pi.method_code from payment_intents pi where pi.business_id = o.business_id and pi.id = o.intent_id), '')::text as intent_method
from storefront_orders o
where o.business_id = @business_id and o.outlet_id = @outlet_id and o.status in ('confirmed', 'processing') and o.order_id is null and o.id > @after
order by o.id limit @max_rows;

-- name: LockBill :one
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

-- name: DefaultOutlet :one
-- The first active outlet, the shop's default when the owner did not choose.
select id from outlets where business_id = @business_id and archived_at is null order by created_at, id limit 1;

-- name: OutletExists :one
select exists (select 1 from outlets where business_id = @business_id and id = @id and archived_at is null)::bool as ok;

-- name: ScanBusinessIDs :many
-- Every business that is not deleted, ids only (the retention job), through scan_business_ids() of 0025_business_scan.sql.
select scan_business_ids()::uuid as id;

-- name: SetShipmentBooking :execrows
update storefront_shipments set tracking_no = @tracking_no, provider_ref = @provider_ref, updated_at = now()
where business_id = @business_id and id = @id;

-- name: ShopName :one
select b.name from businesses b where b.id = @business_id;

-- name: AwaitingByIntent :one
-- The QRIS order a payment intent belongs to (the intent events of core/payments name only the intent).
select id, outlet_id, total, status, payment_status from storefront_orders
where business_id = @business_id and intent_id = @intent_id and pay_method = 'qris';

-- name: LockVariantStock :exec
-- Serializes the orders that reserve the same variant of a business: a transaction-level advisory lock, taken in variant id
-- order by the caller so two carts never wait on each other in a cycle. key is "<business_id>:<variant_id>".
select pg_advisory_xact_lock(hashtextextended(@key::text, 0));

-- name: InsertHold :exec
insert into storefront_stock_holds (business_id, order_id, variant_id, outlet_id, qty, expires_at)
values (@business_id, @order_id, @variant_id, @outlet_id, @qty, sqlc.narg('expires_at'));

-- name: ReleaseHolds :exec
-- Cancelled, rejected, expired, returned or completed: the stock is free again. Releasing twice changes nothing.
update storefront_stock_holds set released_at = now()
where business_id = @business_id and order_id = @order_id and released_at is null;

-- name: SetHoldExpiry :exec
-- The owner confirmed (null: no expiry any more), or a lapsed hold was taken again.
update storefront_stock_holds set expires_at = sqlc.narg('expires_at')
where business_id = @business_id and order_id = @order_id and released_at is null;

-- name: HoldsOfOrder :many
select variant_id, qty, expires_at, released_at from storefront_stock_holds
where business_id = @business_id and order_id = @order_id order by variant_id;

-- name: ExpiredHoldOrders :many
-- Orders that still wait for the owner (cash on delivery, transfer) whose hold lapsed. A QRIS order ends with its intent.
select distinct o.id, o.outlet_id from storefront_stock_holds h
join storefront_orders o on o.business_id = h.business_id and o.id = h.order_id
where h.business_id = @business_id and h.released_at is null and h.expires_at <= @now::timestamptz
  and o.status = 'awaiting_payment' and o.pay_method <> 'qris'
limit 50;

-- name: OutletAddress :one
select coalesce(address, '')::text as address from outlets where business_id = @business_id and id = @id;

-- name: ProductPhoto :one
-- The photo of a product that is listed in the shop (and not archived), or no row.
select p.image_file_id from storefront_products sp
join products p on p.business_id = sp.business_id and p.id = sp.product_id
where sp.business_id = @business_id and sp.product_id = @product_id and p.archived_at is null and p.image_file_id is not null;

-- Module sales.online_orders (MOD-06). Every query runs in tenant.Tx (the webhook's store lookup is plain SQL in
-- service_webhook.go: a function sqlc cannot type). Spec: docs/specs/modules/sales-online-orders.md.

-- name: ListChannels :many
select c.id, c.name, c.commission_bp, c.payment_method_code, c.provider_code, c.provider_store_ref,
       c.inbound_outlet_id, c.sort, c.archived_at, c.created_at,
       (select count(*) from online_channel_prices p where p.business_id = c.business_id and p.channel_id = c.id)::int as price_count
from online_channels c
where c.business_id = @business_id and (@include_archived::boolean or c.archived_at is null)
order by c.archived_at nulls first, c.sort, lower(c.name), c.id;

-- name: GetChannel :one
select id, name, commission_bp, payment_method_code, provider_code, provider_store_ref,
       inbound_outlet_id, sort, archived_at, created_at
from online_channels
where business_id = @business_id and id = @id;

-- name: InsertChannel :execrows
insert into online_channels (id, business_id, name, commission_bp, payment_method_code, provider_code,
                             provider_store_ref, inbound_outlet_id, sort)
values (@id, @business_id, @name, @commission_bp, sqlc.narg('payment_method_code'), sqlc.narg('provider_code'),
        sqlc.narg('provider_store_ref'), sqlc.narg('inbound_outlet_id'), @sort)
on conflict (id) do nothing;

-- name: UpdateChannel :exec
update online_channels
set name = @name, commission_bp = @commission_bp, payment_method_code = sqlc.narg('payment_method_code'),
    provider_code = sqlc.narg('provider_code'), provider_store_ref = sqlc.narg('provider_store_ref'),
    inbound_outlet_id = sqlc.narg('inbound_outlet_id'), sort = @sort, archived_at = sqlc.narg('archived_at'),
    updated_at = now()
where business_id = @business_id and id = @id;

-- name: ManualMethodExists :one
select exists (
    select 1 from payment_methods
    where business_id = @business_id and code = @code and kind = 'manual' and enabled
) as ok;

-- name: OutletExists :one
select exists (select 1 from outlets where business_id = @business_id and id = @id) as ok;

-- name: ReadChannels :many
-- The channels a device pulls by id: name, settlement method and the price per variant. No commission.
select c.id, c.name, c.payment_method_code, c.sort, c.archived_at,
       coalesce((
         select jsonb_object_agg(p.variant_id::text, p.price)
         from online_channel_prices p where p.business_id = c.business_id and p.channel_id = c.id
       ), '{}'::jsonb)::jsonb as prices
from online_channels c
where c.business_id = @business_id and c.id = any(@ids::uuid[]);

-- name: SnapshotChannels :many
select c.id, c.name, c.payment_method_code, c.sort, c.archived_at,
       coalesce((
         select jsonb_object_agg(p.variant_id::text, p.price)
         from online_channel_prices p where p.business_id = c.business_id and p.channel_id = c.id
       ), '{}'::jsonb)::jsonb as prices
from online_channels c
where c.business_id = @business_id and c.archived_at is null and c.id > @after
order by c.id
limit @max_rows;

-- name: ListPrices :many
select variant_id, price from online_channel_prices
where business_id = @business_id and channel_id = @channel_id
order by variant_id;

-- name: CountVariants :one
select count(*)::int from product_variants
where business_id = @business_id and id = any(@ids::uuid[]);

-- name: UpsertPrice :exec
insert into online_channel_prices (business_id, channel_id, variant_id, price)
values (@business_id, @channel_id, @variant_id, @price)
on conflict (business_id, channel_id, variant_id) do update set price = excluded.price, updated_at = now();

-- name: DeletePrice :exec
delete from online_channel_prices
where business_id = @business_id and channel_id = @channel_id and variant_id = @variant_id;

-- name: GetMember :one
select m.id, m.role, m.status, m.permissions_add, m.permissions_remove,
       (m.all_outlets or exists (
            select 1 from membership_outlets mo
            where mo.membership_id = m.id and mo.outlet_id = @outlet_id)) as outlet_ok
from memberships m
where m.business_id = @business_id and m.id = @id;

-- name: LockOrder :one
select id, outlet_id, status from orders
where business_id = @business_id and id = @id
for update;

-- name: GetLink :one
select id, channel_id, channel_name, commission_bp, external_ref, source from online_order_links
where business_id = @business_id and order_id = @order_id;

-- name: InsertLink :exec
insert into online_order_links (id, business_id, order_id, channel_id, channel_name, commission_bp, external_ref, source, tagged_by)
values (@id, @business_id, @order_id, @channel_id, @channel_name, @commission_bp, sqlc.narg('external_ref'), @source, sqlc.narg('tagged_by'));

-- name: UpdateLink :exec
update online_order_links
set channel_id = @channel_id, channel_name = @channel_name, commission_bp = @commission_bp,
    external_ref = sqlc.narg('external_ref'), tagged_by = sqlc.narg('tagged_by'), updated_at = now()
where business_id = @business_id and order_id = @order_id;

-- name: InsertChangeLog :exec
insert into change_log (business_id, outlet_id, entity, entity_id, op)
values (@business_id, @outlet_id, @entity, @entity_id, @op);

-- name: VariantsBySKU :many
select id, sku from product_variants
where business_id = @business_id and sku = any(@skus::text[]) and archived_at is null;

-- name: InsertInbound :one
insert into online_inbound_orders (id, business_id, outlet_id, channel_id, provider_code, provider_event_id,
                                   external_ref, customer_name, note, lines, total, received_at)
values (@id, @business_id, @outlet_id, @channel_id, @provider_code, @provider_event_id,
        sqlc.narg('external_ref'), sqlc.narg('customer_name'), sqlc.narg('note'), @lines, @total, @received_at)
on conflict (business_id, provider_code, provider_event_id) do nothing
returning id;

-- name: LockInbound :one
select id, outlet_id, channel_id, external_ref, status, order_id from online_inbound_orders
where business_id = @business_id and id = @id
for update;

-- name: DecideInbound :exec
update online_inbound_orders
set status = @status, order_id = sqlc.narg('order_id'), decided_by = sqlc.narg('decided_by'), decided_at = now()
where business_id = @business_id and id = @id and status = 'pending';

-- name: ReadInbound :many
select id, outlet_id, channel_id, external_ref, customer_name, note, lines, total, status, received_at
from online_inbound_orders
where business_id = @business_id and outlet_id = @outlet_id and id = any(@ids::uuid[]);

-- name: SnapshotInbound :many
select id, outlet_id, channel_id, external_ref, customer_name, note, lines, total, status, received_at
from online_inbound_orders
where business_id = @business_id and outlet_id = @outlet_id and status = 'pending' and id > @after
order by id
limit @max_rows;

-- name: ChannelReport :many
-- Sales per channel of orders closed in [from_ts, to_ts) that carry a link. Channel name and commission rate are
-- the copies on the link. gross is the order total; refunds the total given back; the commission estimate is
-- half-up integer maths on what stayed (total less refunds), per order.
select l.channel_id,
       (array_agg(l.channel_name order by l.created_at desc))[1]::text as channel_name,
       count(*)::bigint as order_count,
       coalesce(sum(o.total), 0)::bigint as gross,
       coalesce(sum(o.refunded_total), 0)::bigint as refunds,
       coalesce(sum(((o.total - o.refunded_total) * l.commission_bp + 5000) / 10000), 0)::bigint as commission_estimate
from online_order_links l
join orders o on o.business_id = l.business_id and o.id = l.order_id
where l.business_id = @business_id
  and o.status in ('paid', 'partially_refunded', 'refunded')
  and o.closed_at >= @from_ts and o.closed_at < @to_ts
  and (sqlc.narg(outlet_ids)::uuid[] is null or o.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
group by l.channel_id
order by gross desc, l.channel_id;

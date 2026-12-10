-- Module sales.marketplace (MOD-11). Every query runs in tenant.Tx (the webhook's shop lookup is plain SQL in
-- orders.go: a function sqlc cannot type). Spec: docs/specs/modules/sales-marketplace.md.

-- name: ListShops :many
select s.id, s.provider_code, s.name, s.shop_ref, s.outlet_id, o.name as outlet_name, s.buffer_qty, s.fee_bp,
       s.archived_at, s.created_at,
       (select count(*) from marketplace_listings l where l.business_id = s.business_id and l.shop_id = s.id)::int as listing_count,
       (select count(*) from marketplace_listings l where l.business_id = s.business_id and l.shop_id = s.id and l.variant_id is not null)::int as mapped_count,
       (select count(*) from marketplace_listings l where l.business_id = s.business_id and l.shop_id = s.id and l.push_status = 'failed')::int as failed_count
from marketplace_shops s
join outlets o on o.business_id = s.business_id and o.id = s.outlet_id
where s.business_id = @business_id and (@include_archived::boolean or s.archived_at is null)
order by s.archived_at nulls first, s.created_at, s.id;

-- name: GetShop :one
select s.id, s.provider_code, s.name, s.shop_ref, s.outlet_id, o.name as outlet_name, s.buffer_qty, s.fee_bp,
       s.archived_at, s.created_at,
       (select count(*) from marketplace_listings l where l.business_id = s.business_id and l.shop_id = s.id)::int as listing_count,
       (select count(*) from marketplace_listings l where l.business_id = s.business_id and l.shop_id = s.id and l.variant_id is not null)::int as mapped_count,
       (select count(*) from marketplace_listings l where l.business_id = s.business_id and l.shop_id = s.id and l.push_status = 'failed')::int as failed_count
from marketplace_shops s
join outlets o on o.business_id = s.business_id and o.id = s.outlet_id
where s.business_id = @business_id and s.id = @id;

-- name: InsertShop :execrows
insert into marketplace_shops (id, business_id, provider_code, name, shop_ref, outlet_id, buffer_qty, fee_bp)
values (@id, @business_id, @provider_code, @name, @shop_ref, @outlet_id, @buffer_qty, @fee_bp)
on conflict (id) do nothing;

-- name: UpdateShop :exec
update marketplace_shops
set name = @name, outlet_id = @outlet_id, buffer_qty = @buffer_qty, fee_bp = @fee_bp, archived_at = sqlc.narg('archived_at'),
    updated_at = now()
where business_id = @business_id and id = @id;

-- name: OutletActive :one
select exists (select 1 from outlets where business_id = @business_id and id = @id and archived_at is null) as ok;

-- name: ListListings :many
-- Listings of a shop with the variant they are mapped to, the variant an equal SKU suggests (only for an
-- unmapped listing, and only a variant no other listing of the shop uses), and whether a push waits.
select l.id, l.shop_id, l.listing_ref, l.title, l.sku, l.variant_id, l.sync_enabled, l.push_status,
       l.last_pushed_qty, l.last_push_at, l.last_push_error, l.created_at,
       coalesce(p.name, '')::text as product_name, coalesce(v.name, '')::text as variant_name,
       coalesce(v.sku, '')::text as variant_sku, coalesce(p.track_stock, true)::boolean as track_stock,
       coalesce(sv.id, '00000000-0000-0000-0000-000000000000'::uuid)::uuid as suggested_variant_id,
       coalesce(sp.name, '')::text as suggested_product_name, coalesce(sv.name, '')::text as suggested_variant_name,
       (j.id is not null)::boolean as push_pending,
       coalesce(j.dead, false)::boolean as push_dead,
       coalesce(j.attempts, 0)::int as push_attempts
from marketplace_listings l
left join product_variants v on v.business_id = l.business_id and v.id = l.variant_id
left join products p on p.business_id = v.business_id and p.id = v.product_id
left join lateral (
    select v2.id, v2.name, v2.product_id from product_variants v2
    where v2.business_id = l.business_id and l.variant_id is null and l.sku is not null
      and lower(v2.sku) = lower(l.sku) and v2.archived_at is null
      and not exists (select 1 from marketplace_listings l2
                      where l2.business_id = l.business_id and l2.shop_id = l.shop_id and l2.variant_id = v2.id)
    limit 1
) sv on true
left join products sp on sp.business_id = l.business_id and sp.id = sv.product_id
left join marketplace_push_jobs j on j.business_id = l.business_id and j.listing_id = l.id
where l.business_id = @business_id and l.shop_id = @shop_id
order by lower(l.title), l.id;

-- name: GetListing :one
select id, shop_id, listing_ref, title, sku, variant_id, sync_enabled, push_status, last_pushed_qty, last_push_at,
       last_push_error, created_at
from marketplace_listings
where business_id = @business_id and id = @id;

-- name: InsertListing :execrows
insert into marketplace_listings (id, business_id, shop_id, listing_ref, title, sku)
values (@id, @business_id, @shop_id, @listing_ref, @title, sqlc.narg('sku'))
on conflict (business_id, shop_id, listing_ref) do nothing;

-- name: ListingByRef :one
select id, variant_id from marketplace_listings
where business_id = @business_id and shop_id = @shop_id and listing_ref = @listing_ref;

-- name: SetListingMapping :exec
update marketplace_listings
set variant_id = sqlc.narg('variant_id'), updated_at = now()
where business_id = @business_id and id = @id;

-- name: SetListingSync :exec
update marketplace_listings set sync_enabled = @sync_enabled, updated_at = now()
where business_id = @business_id and id = @id;

-- name: VariantForMapping :one
select v.id, (v.archived_at is not null)::boolean as archived, (p.archived_at is not null)::boolean as product_archived
from product_variants v join products p on p.business_id = v.business_id and p.id = v.product_id
where v.business_id = @business_id and v.id = @id;

-- name: SearchVariants :many
select v.id, p.name as product_name, v.name as variant_name, v.sku, p.track_stock
from product_variants v join products p on p.business_id = v.business_id and p.id = v.product_id
where v.business_id = @business_id and v.archived_at is null and p.archived_at is null
  and (@search::text = '' or p.name ilike '%' || @search::text || '%' or v.name ilike '%' || @search::text || '%'
       or v.sku ilike '%' || @search::text || '%')
order by lower(p.name), lower(v.name), v.id
limit @lim;

-- name: AutoMapListings :many
-- Maps every unmapped listing of the shop whose SKU equals exactly one active variant's SKU (any letter case)
-- that no listing of the shop uses; two listings that suggest the same variant: the earlier id wins.
with candidates as (
    select l.id as listing_id, (array_agg(v.id))[1] as variant_id
    from marketplace_listings l
    join product_variants v on v.business_id = l.business_id and lower(v.sku) = lower(l.sku) and v.archived_at is null
    where l.business_id = @business_id and l.shop_id = @shop_id and l.variant_id is null and l.sku is not null
      and not exists (select 1 from marketplace_listings l2
                      where l2.business_id = l.business_id and l2.shop_id = l.shop_id and l2.variant_id = v.id)
    group by l.id
    having count(*) = 1
), picked as (
    select distinct on (variant_id) listing_id, variant_id from candidates order by variant_id, listing_id
)
update marketplace_listings l
set variant_id = picked.variant_id, updated_at = now()
from picked
where l.business_id = @business_id and l.id = picked.listing_id
returning l.id;

-- name: EnqueuePushForListing :exec
-- One pending job per listing: a second enqueue only moves the job (debounce). not_before is the debounce end,
-- never later than first_at + max_delay_secs, so a busy variant still pushes. A job that is backing off keeps its
-- retry time; a dead one (too many failures) comes back to life. force skips the "same quantity" shortcut.
insert into marketplace_push_jobs (id, business_id, listing_id, force, not_before, first_at)
values (gen_random_uuid(), @business_id, @listing_id, @force, @not_before, @now)
on conflict (business_id, listing_id) do update set
    rev = marketplace_push_jobs.rev + 1,
    force = marketplace_push_jobs.force or excluded.force,
    first_at = case when marketplace_push_jobs.dead then @now else marketplace_push_jobs.first_at end,
    not_before = case
        when marketplace_push_jobs.dead then @not_before
        when marketplace_push_jobs.attempts > 0 and not excluded.force then marketplace_push_jobs.not_before
        else least(@not_before::timestamptz, marketplace_push_jobs.first_at + make_interval(secs => @max_delay_secs::int))
    end,
    attempts = case when marketplace_push_jobs.dead or excluded.force then 0 else marketplace_push_jobs.attempts end,
    dead = false;

-- name: EnqueuePushForVariant :execrows
-- A stock movement of a variant in an outlet: queue every sync-enabled listing mapped to it in a shop that sells
-- from that outlet.
insert into marketplace_push_jobs (id, business_id, listing_id, not_before, first_at)
select gen_random_uuid(), l.business_id, l.id, @not_before, @now
from marketplace_listings l
join marketplace_shops s on s.business_id = l.business_id and s.id = l.shop_id
where l.business_id = @business_id and l.variant_id = @variant_id and l.sync_enabled
  and s.archived_at is null and s.outlet_id = @outlet_id
on conflict (business_id, listing_id) do update set
    rev = marketplace_push_jobs.rev + 1,
    first_at = case when marketplace_push_jobs.dead then @now else marketplace_push_jobs.first_at end,
    not_before = case
        when marketplace_push_jobs.dead then @not_before
        when marketplace_push_jobs.attempts > 0 then marketplace_push_jobs.not_before
        else least(@not_before::timestamptz, marketplace_push_jobs.first_at + make_interval(secs => @max_delay_secs::int))
    end,
    attempts = case when marketplace_push_jobs.dead then 0 else marketplace_push_jobs.attempts end,
    dead = false;

-- name: EnqueuePushForShop :execrows
-- The buffer or the outlet of a shop changed: every sync-enabled mapped listing needs the new quantity.
insert into marketplace_push_jobs (id, business_id, listing_id, force, not_before, first_at)
select gen_random_uuid(), l.business_id, l.id, true, @not_before, @now
from marketplace_listings l
where l.business_id = @business_id and l.shop_id = @shop_id and l.variant_id is not null and l.sync_enabled
on conflict (business_id, listing_id) do update set
    rev = marketplace_push_jobs.rev + 1, force = true, attempts = 0, dead = false,
    not_before = @not_before, first_at = @now;

-- name: ClaimPushJobs :many
-- Due jobs of the business, locked until lock_until so two workers never push the same one.
update marketplace_push_jobs j
set locked_until = @lock_until
where j.business_id = @business_id and j.id in (
    select j2.id from marketplace_push_jobs j2
    where j2.business_id = @business_id and not j2.dead and j2.not_before <= @now
      and (j2.locked_until is null or j2.locked_until < @now)
    order by j2.not_before, j2.id
    limit @lim
    for update skip locked
)
returning j.id, j.listing_id, j.rev, j.force, j.attempts;

-- name: PushContext :one
-- What a push needs: the listing, its shop, and the whole units on hand (floor; below zero counts as zero later).
select l.id as listing_id, l.push_seq, l.listing_ref, l.variant_id, l.sync_enabled, l.push_status, l.last_pushed_qty,
       s.id as shop_id, s.provider_code, s.shop_ref, s.outlet_id, s.buffer_qty, s.archived_at as shop_archived_at,
       coalesce(p.track_stock, false)::boolean as track_stock,
       floor(coalesce(b.on_hand, 0))::bigint as on_hand_whole
from marketplace_listings l
join marketplace_shops s on s.business_id = l.business_id and s.id = l.shop_id
left join product_variants v on v.business_id = l.business_id and v.id = l.variant_id
left join products p on p.business_id = v.business_id and p.id = v.product_id
left join stock_balances b on b.business_id = l.business_id and b.outlet_id = s.outlet_id and b.variant_id = l.variant_id
where l.business_id = @business_id and l.id = @listing_id;

-- name: DeletePushJobIfRev :execrows
delete from marketplace_push_jobs where business_id = @business_id and id = @id and rev = @rev;

-- name: DeletePushJobByListing :exec
delete from marketplace_push_jobs where business_id = @business_id and listing_id = @listing_id;

-- name: DeletePushJob :exec
delete from marketplace_push_jobs where business_id = @business_id and id = @id;

-- name: UnlockPushJob :exec
-- A newer enqueue arrived while this one was pushing: run again soon, with the retry counter reset.
update marketplace_push_jobs set locked_until = null, attempts = 0, last_error = null
where business_id = @business_id and id = @id;

-- name: FailPushJob :exec
update marketplace_push_jobs
set attempts = attempts + 1, not_before = @not_before, locked_until = null, dead = @dead, last_error = @last_error
where business_id = @business_id and id = @id;

-- name: MarkListingPush :exec
update marketplace_listings
set push_status = @push_status, last_pushed_qty = sqlc.narg('last_pushed_qty'), last_push_at = @at,
    push_seq = push_seq + (case when @push_status::text = 'ok' then 1 else 0 end),
    last_push_error = sqlc.narg('last_push_error'), updated_at = now()
where business_id = @business_id and id = @id;

-- name: InsertPushLog :exec
insert into marketplace_push_log (id, business_id, listing_id, idempotency_key, qty, status, attempt, error, created_at)
values (@id, @business_id, @listing_id, @idempotency_key, @qty, @status, @attempt, sqlc.narg('error'), @at)
on conflict do nothing;

-- name: ListPushLog :many
select id, idempotency_key, qty, status, attempt, error, created_at
from marketplace_push_log
where business_id = @business_id and listing_id = @listing_id
order by created_at desc, id desc
limit @lim;

-- name: InsertWebhookEvent :execrows
insert into marketplace_webhook_events (id, business_id, provider_code, event_id, event_type)
values (@id, @business_id, @provider_code, @event_id, @event_type)
on conflict (business_id, provider_code, event_id) do nothing;

-- name: LinkWebhookEvent :exec
update marketplace_webhook_events set order_id = @order_id
where business_id = @business_id and provider_code = @provider_code and event_id = @event_id;

-- name: InsertOrder :execrows
insert into marketplace_orders (id, business_id, shop_id, outlet_id, external_ref, customer_name, note, total, fee_bp,
                                unmapped_lines, ordered_at)
values (@id, @business_id, @shop_id, @outlet_id, @external_ref, sqlc.narg('customer_name'), sqlc.narg('note'), @total,
        @fee_bp, @unmapped_lines, @ordered_at)
on conflict (business_id, shop_id, external_ref) do nothing;

-- name: InsertOrderLine :exec
insert into marketplace_order_lines (id, business_id, order_id, line_no, listing_id, listing_ref, name, sku, variant_id,
                                     qty, unit_price)
values (@id, @business_id, @order_id, @line_no, sqlc.narg('listing_id'), @listing_ref, @name, sqlc.narg('sku'),
        sqlc.narg('variant_id'), @qty, @unit_price);

-- name: SetLinesStockApplied :exec
update marketplace_order_lines set stock_applied = true
where business_id = @business_id and id = any(@ids::uuid[]);

-- name: LockOrderByRef :one
select id, outlet_id, status, external_ref, ordered_at
from marketplace_orders
where business_id = @business_id and shop_id = @shop_id and external_ref = @external_ref
for update;

-- name: OrderLinesForStock :many
select id, variant_id, qty, stock_applied
from marketplace_order_lines
where business_id = @business_id and order_id = @order_id
order by line_no;

-- name: CancelOrder :exec
update marketplace_orders set status = 'cancelled', cancelled_at = @at
where business_id = @business_id and id = @id and status = 'active';

-- name: ListOrders :many
select o.id, o.shop_id, s.name as shop_name, o.outlet_id, o.external_ref, o.status, o.customer_name, o.note, o.total,
       o.fee_bp, o.unmapped_lines, o.ordered_at, o.cancelled_at,
       ((o.total * o.fee_bp + 5000) / 10000)::bigint as fee_estimate
from marketplace_orders o
join marketplace_shops s on s.business_id = o.business_id and s.id = o.shop_id
where o.business_id = @business_id
  and (sqlc.narg('shop_id')::uuid is null or o.shop_id = sqlc.narg('shop_id')::uuid)
  and (sqlc.narg('status')::text is null or o.status = sqlc.narg('status')::text)
  and (sqlc.narg('outlet_ids')::uuid[] is null or o.outlet_id = any(sqlc.narg('outlet_ids')::uuid[]))
  and (sqlc.narg('after_at')::timestamptz is null or (o.ordered_at, o.id) < (sqlc.narg('after_at')::timestamptz, sqlc.narg('after_id')::uuid))
order by o.ordered_at desc, o.id desc
limit @lim;

-- name: OrderLinesOf :many
select id, order_id, line_no, listing_ref, name, sku, variant_id, qty, unit_price, stock_applied
from marketplace_order_lines
where business_id = @business_id and order_id = any(@order_ids::uuid[])
order by order_id, line_no;

-- name: ChannelReport :many
-- Per shop: active orders (count, gross), cancelled ones, and the fee estimate from the percent copied on each
-- order, rounded half up per order with whole numbers. Days are local days of the business, resolved by the caller.
select s.id as shop_id, s.name as shop_name,
       count(*) filter (where o.status = 'active')::bigint as order_count,
       coalesce(sum(o.total) filter (where o.status = 'active'), 0)::bigint as gross,
       count(*) filter (where o.status = 'cancelled')::bigint as cancelled_count,
       coalesce(sum(o.total) filter (where o.status = 'cancelled'), 0)::bigint as cancelled_total,
       coalesce(sum((o.total * o.fee_bp + 5000) / 10000) filter (where o.status = 'active'), 0)::bigint as fee_estimate
from marketplace_orders o
join marketplace_shops s on s.business_id = o.business_id and s.id = o.shop_id
where o.business_id = @business_id and o.ordered_at >= @from_ts and o.ordered_at < @to_ts
  and (sqlc.narg('outlet_ids')::uuid[] is null or o.outlet_id = any(sqlc.narg('outlet_ids')::uuid[]))
group by s.id, s.name
order by lower(s.name), s.id;

-- name: CatalogForImport :many
-- The mock marketplace's catalog is made from the business's own tracked variants (see ImportListings).
select v.id, p.name as product_name, v.name as variant_name, v.sku
from product_variants v join products p on p.business_id = v.business_id and p.id = v.product_id
where v.business_id = @business_id and v.archived_at is null and p.archived_at is null and p.track_stock
order by lower(p.name), lower(v.name), v.id
limit @lim;

-- name: InsertAuditLog :exec
insert into audit_log (business_id, actor_membership_id, actor_user_id, action, target_type, target_id, data)
values (@business_id, @actor_membership_id, @actor_user_id, @action, @target_type, @target_id, @data);

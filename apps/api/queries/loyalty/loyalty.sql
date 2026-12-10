-- Module loyalty.promo. Every query runs inside a tenant transaction (row level security decides the
-- business; business_id is still passed so keys and plans stay tight).

-- name: GetSettings :one
select earn_amount, earn_points, redeem_value, redeem_min_points, redeem_max_bp, updated_at
from loyalty_settings where business_id = @business_id;

-- name: UpsertSettings :one
insert into loyalty_settings (business_id, earn_amount, earn_points, redeem_value, redeem_min_points, redeem_max_bp, updated_at)
values (@business_id, @earn_amount, @earn_points, @redeem_value, @redeem_min_points, @redeem_max_bp, now())
on conflict (business_id) do update set
    earn_amount = excluded.earn_amount, earn_points = excluded.earn_points, redeem_value = excluded.redeem_value,
    redeem_min_points = excluded.redeem_min_points, redeem_max_bp = excluded.redeem_max_bp, updated_at = now()
returning earn_amount, earn_points, redeem_value, redeem_min_points, redeem_max_bp, updated_at;

-- name: ListTiers :many
select id, name, min_points, earn_multiplier_bp, created_at, updated_at
from loyalty_tiers where business_id = @business_id and archived_at is null
order by min_points;

-- name: GetTier :one
select id, name, min_points, earn_multiplier_bp, archived_at from loyalty_tiers
where business_id = @business_id and id = @id;

-- name: InsertTier :exec
insert into loyalty_tiers (id, business_id, name, min_points, earn_multiplier_bp)
values (@id, @business_id, @name, @min_points, @earn_multiplier_bp);

-- name: UpdateTier :execrows
update loyalty_tiers set name = @name, min_points = @min_points, earn_multiplier_bp = @earn_multiplier_bp,
    archived_at = case when @archived::boolean then coalesce(archived_at, now()) else null end, updated_at = now()
where business_id = @business_id and id = @id;

-- name: ListPromos :many
select id, name, active, starts_on, ends_on, days_mask, start_minute, end_minute, min_subtotal, members_only,
       scope, category_id, product_id, reward_kind, reward_value, archived_at, created_at, updated_at
from loyalty_promos where business_id = @business_id and archived_at is null
order by created_at, id;

-- name: GetPromo :one
select id, name, active, starts_on, ends_on, days_mask, start_minute, end_minute, min_subtotal, members_only,
       scope, category_id, product_id, reward_kind, reward_value, archived_at, created_at, updated_at
from loyalty_promos where business_id = @business_id and id = @id;

-- name: InsertPromo :exec
insert into loyalty_promos (id, business_id, name, active, starts_on, ends_on, days_mask, start_minute, end_minute,
    min_subtotal, members_only, scope, category_id, product_id, reward_kind, reward_value)
values (@id, @business_id, @name, @active, @starts_on, @ends_on, @days_mask, @start_minute, @end_minute,
    @min_subtotal, @members_only, @scope, @category_id, @product_id, @reward_kind, @reward_value);

-- name: UpdatePromo :execrows
update loyalty_promos set name = @name, active = @active, starts_on = @starts_on, ends_on = @ends_on,
    days_mask = @days_mask, start_minute = @start_minute, end_minute = @end_minute, min_subtotal = @min_subtotal,
    members_only = @members_only, scope = @scope, category_id = @category_id, product_id = @product_id,
    reward_kind = @reward_kind, reward_value = @reward_value,
    archived_at = case when @archived::boolean then coalesce(archived_at, now()) else null end, updated_at = now()
where business_id = @business_id and id = @id;

-- name: CustomerExists :one
select name, archived_at is not null as archived from customers where business_id = @business_id and id = @id;

-- name: EnsureBalance :exec
insert into loyalty_balances (business_id, customer_id) values (@business_id, @customer_id)
on conflict (business_id, customer_id) do nothing;

-- name: LockBalance :one
-- Serialises everything that changes one customer's points (an overdraw check must see the others).
select points, lifetime_points from loyalty_balances
where business_id = @business_id and customer_id = @customer_id for update;

-- name: AddToBalance :one
update loyalty_balances set points = points + @points::bigint,
    lifetime_points = greatest(lifetime_points + @lifetime::bigint, 0), updated_at = now()
where business_id = @business_id and customer_id = @customer_id
returning points, lifetime_points;

-- name: InsertLedger :execrows
-- A repeated source_key writes nothing (idempotent), which the caller reads as "already done".
insert into loyalty_points_ledger (id, business_id, customer_id, kind, points, order_id, refund_id, base_amount,
    source_key, note, created_by, created_at)
values (@id, @business_id, @customer_id, @kind, @points, @order_id, @refund_id, @base_amount,
    @source_key, @note, @created_by, @created_at)
on conflict (business_id, source_key) do nothing;

-- name: LedgerOfOrder :many
select id, customer_id, kind, points, refund_id, base_amount, source_key
from loyalty_points_ledger where business_id = @business_id and order_id = @order_id
order by recorded_at, id;

-- name: LedgerOfCustomer :many
select id, kind, points, order_id, refund_id, note, created_at
from loyalty_points_ledger
where business_id = @business_id and customer_id = @customer_id
  and (sqlc.narg('before')::timestamptz is null or created_at < sqlc.narg('before')::timestamptz)
order by created_at desc, id desc
limit @max_rows;

-- name: ListMembers :many
select c.id as customer_id, c.name, c.phone, b.points, b.lifetime_points, b.updated_at, b.active
from loyalty_balances b
join customers c on c.business_id = b.business_id and c.id = b.customer_id
where b.business_id = @business_id
  and (@q::text = '' or c.name ilike '%' || @q::text || '%' or coalesce(c.phone, '') like '%' || @q::text || '%')
order by b.points desc, c.name, c.id
limit @max_rows;

-- name: GetBalance :one
select points, lifetime_points, updated_at, active from loyalty_balances
where business_id = @business_id and customer_id = @customer_id;

-- name: InsertChangeLog :exec
insert into change_log (business_id, outlet_id, entity, entity_id, op)
values (@business_id, null, @entity, @entity_id, @op);

-- name: InsertAuditLog :exec
insert into audit_log (business_id, actor_membership_id, actor_user_id, action, target_type, target_id, data)
values (@business_id, @actor_membership_id, @actor_user_id, @action, @target_type, @target_id, @data);

-- name: DeviceBalancesByID :many
select customer_id, points, lifetime_points, updated_at, active from loyalty_balances
where business_id = @business_id and customer_id = any(@ids::uuid[]);

-- name: DeviceBalances :many
select customer_id, points, lifetime_points, updated_at, active from loyalty_balances
where business_id = @business_id and customer_id > @after
order by customer_id limit @max_rows;

-- name: DevicePromosByID :many
select id, name, active, starts_on, ends_on, days_mask, start_minute, end_minute, min_subtotal, members_only,
       scope, category_id, product_id, reward_kind, reward_value, archived_at
from loyalty_promos where business_id = @business_id and id = any(@ids::uuid[]);

-- name: DevicePromos :many
select id, name, active, starts_on, ends_on, days_mask, start_minute, end_minute, min_subtotal, members_only,
       scope, category_id, product_id, reward_kind, reward_value, archived_at
from loyalty_promos where business_id = @business_id and archived_at is null and id > @after
order by id limit @max_rows;

-- name: LedgerKinds :many
select kind, coalesce(sum(points), 0)::bigint as points from loyalty_points_ledger
where business_id = @business_id and customer_id = @customer_id group by kind;

-- name: GetActor :one
-- The member a loyalty.redeem says acted (read-only look at memberships, like core/sales does).
select role, status, permissions_add, permissions_remove from memberships
where business_id = @business_id and id = @id;

-- name: BusinessTimezone :one
select timezone from businesses where id = @business_id;

-- name: VariantProduct :one
-- The product and category of a sold variant, from the catalog (never from the device's claim).
select p.id as product_id, p.category_id
from product_variants v
join products p on p.business_id = v.business_id and p.id = v.product_id
where v.business_id = @business_id and v.id = @id;

-- name: OrderCustomer :one
-- The customer of a sale on the server; the row exists only once the sale was stored.
select customer_id from orders where business_id = @business_id and id = @id;

-- name: OrderStatus :one
select status from orders where business_id = @business_id and id = @id;

-- name: ListPointRules :many
-- Rules with the name of what they point at, for the admin list.
select r.id, r.scope, r.product_id, r.category_id, r.mode, r.points, r.amount, r.active, r.created_at,
       coalesce(p.name, c.name, '')::text as target_name
from loyalty_point_rules r
left join products p on p.business_id = r.business_id and p.id = r.product_id
left join categories c on c.business_id = r.business_id and c.id = r.category_id
where r.business_id = @business_id and r.archived_at is null
order by r.created_at, r.id;

-- name: GetPointRule :one
select id, scope, product_id, category_id, mode, points, amount, active, archived_at, created_at
from loyalty_point_rules where business_id = @business_id and id = @id;

-- name: InsertPointRule :exec
insert into loyalty_point_rules (id, business_id, scope, product_id, category_id, mode, points, amount, active)
values (@id, @business_id, @scope, @product_id, @category_id, @mode, @points, @amount, @active);

-- name: UpdatePointRule :execrows
update loyalty_point_rules set mode = @mode, points = @points, amount = @amount, active = @active,
    archived_at = case when @archived::boolean then coalesce(archived_at, now()) else null end, updated_at = now()
where business_id = @business_id and id = @id;

-- name: ActivePointRules :many
select scope, product_id, category_id, mode, points, amount
from loyalty_point_rules where business_id = @business_id and active and archived_at is null;

-- name: OrderEarnLines :many
-- The sold lines of an order as the earn rules read them: product and category from the catalog (never the device),
-- quantity in thousandths, what the line is worth after discounts, and whether it is a reward item (free by points).
select l.id, p.id as product_id, coalesce(l.category_id, p.category_id) as category_id,
       (l.qty * 1000)::bigint as qty_milli, l.net, l.tax_alloc,
       exists (select 1 from order_discounts d
               where d.business_id = l.business_id and d.order_line_id = l.id and d.reason like 'modul:hadiah:%')::boolean as is_reward
from order_lines l
join product_variants v on v.business_id = l.business_id and v.id = l.variant_id
join products p on p.business_id = v.business_id and p.id = v.product_id
where l.business_id = @business_id and l.order_id = @order_id and l.status = 'active';

-- name: ListRewards :many
select r.id, r.name, r.variant_id, r.points_cost, r.active, r.created_at,
       p.id as product_id, p.name as product_name, v.name as variant_name
from loyalty_rewards r
join product_variants v on v.business_id = r.business_id and v.id = r.variant_id
join products p on p.business_id = v.business_id and p.id = v.product_id
where r.business_id = @business_id and r.archived_at is null
order by r.created_at, r.id;

-- name: GetReward :one
select id, name, variant_id, points_cost, active, archived_at, created_at
from loyalty_rewards where business_id = @business_id and id = @id;

-- name: InsertReward :exec
insert into loyalty_rewards (id, business_id, name, variant_id, points_cost, active)
values (@id, @business_id, @name, @variant_id, @points_cost, @active);

-- name: UpdateReward :execrows
update loyalty_rewards set name = @name, variant_id = @variant_id, points_cost = @points_cost, active = @active,
    archived_at = case when @archived::boolean then coalesce(archived_at, now()) else null end, updated_at = now()
where business_id = @business_id and id = @id;

-- name: DeviceRewards :many
-- Rewards a till may offer: on and not archived; the product comes from the catalog.
select r.id, r.name, r.variant_id, r.points_cost, v.product_id
from loyalty_rewards r
join product_variants v on v.business_id = r.business_id and v.id = r.variant_id
where r.business_id = @business_id and r.active and r.archived_at is null
order by r.created_at, r.id;

-- name: SetMemberActive :exec
update loyalty_balances set active = @active, updated_at = now()
where business_id = @business_id and customer_id = @customer_id;

-- name: CustomersByPhonesOrNames :many
-- Customers a points file may mean: by phone (normalised, as stored) or by lower-cased name.
select id, name, phone from customers
where business_id = @business_id
  and (phone = any(@phones::text[]) or lower(btrim(name)) = any(@names::text[]));

-- name: BalancesOf :many
select customer_id, points, active from loyalty_balances
where business_id = @business_id and customer_id = any(@ids::uuid[]);

-- name: BalancesOfLocked :many
-- Same as BalancesOf for a write transaction: the rows are locked (in id order), so a sale or a redeem that runs
-- meanwhile waits and the delta of an import is computed from the balance it will really change.
select customer_id, points, active from loyalty_balances
where business_id = @business_id and customer_id = any(@ids::uuid[])
order by customer_id
for update;

-- name: BalancesToReset :many
-- Every balance that is not zero (locked, in id order, so the amount zeroed is the amount there is); with ids, only those customers.
select customer_id, points from loyalty_balances
where business_id = @business_id and points <> 0
  and (coalesce(cardinality(@ids::uuid[]), 0) = 0 or customer_id = any(@ids::uuid[]))
order by customer_id
for update;

-- name: ProductsByNames :many
-- Products a promo file may name (PAR-23): active ones by lower-cased, trimmed name.
select id, lower(btrim(name))::text as name_key from products
where business_id = @business_id and archived_at is null and lower(btrim(name)) = any(@names::text[]);

-- name: CategoriesByNames :many
select id, lower(btrim(name))::text as name_key from categories
where business_id = @business_id and archived_at is null and lower(btrim(name)) = any(@names::text[]);

-- name: ProductNamesByIDs :many
select id, name from products where business_id = @business_id and id = any(@ids::uuid[]);

-- name: CategoryNamesByIDs :many
select id, name from categories where business_id = @business_id and id = any(@ids::uuid[]);

-- name: RefundedLineIDs :many
-- The order lines a refund gives back (a reward line, worth 0, is one of them: its points are restored).
select order_line_id from refund_lines where business_id = @business_id and refund_id = @refund_id;

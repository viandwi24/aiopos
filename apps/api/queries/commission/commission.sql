-- Module staff.commission (PAR-09). Everything runs inside a tenant transaction; business_id is still
-- named so the indexes lead with it. The ledger is append-only.

-- name: BusinessLocalDate :one
-- The local date (business time zone) of an instant.
select (sqlc.arg(instant)::timestamptz at time zone timezone)::date as local_date from businesses where id = @business_id;

-- name: OrderForCommission :one
-- The order a paid event is about. staff is who closed it (the cashier), else who created it.
select outlet_id, status, tax_inclusive, tax_total, coalesce(closed_by, created_by)::uuid as staff_id,
       coalesce(closed_at, created_at) as sold_at
from orders where business_id = @business_id and id = @id;

-- name: ActiveLinesForCommission :many
-- Active lines of an order with their product, in id order (the order the report also uses to split
-- the tax inside the price).
select l.id, v.product_id, l.category_id, l.net, l.tax_exempt
from order_lines l
join product_variants v on v.business_id = l.business_id and v.id = l.variant_id
where l.business_id = @business_id and l.order_id = @order_id and l.status = 'active'
order by l.id;

-- name: ActiveMembership :one
-- The group of a staff member on a local date: the latest range that covers it, in a group that is not archived.
select m.group_id, g.rate_bp
from commission_members m
join commission_groups g on g.business_id = m.business_id and g.id = m.group_id and g.archived_at is null
where m.business_id = @business_id and m.membership_id = @membership_id
  and m.valid_from <= @on_date and (m.valid_to is null or m.valid_to >= @on_date)
order by m.valid_from desc, m.id
limit 1;

-- name: RulesOfGroup :many
select id, group_id, scope, target_id, rate_bp, created_at
from commission_rules where business_id = @business_id and group_id = @group_id
order by scope, created_at, id;

-- name: InsertLedger :execrows
insert into commission_ledger (id, business_id, outlet_id, membership_id, order_id, order_line_id, refund_id, refund_line_id,
                               base_amount, rate_bp, amount, occurred_at, source_key)
values (@id, @business_id, @outlet_id, @membership_id, @order_id, @order_line_id, @refund_id, @refund_line_id,
        @base_amount, @rate_bp, @amount, @occurred_at, @source_key)
on conflict (business_id, source_key) do nothing;

-- name: SaleRowOfLine :one
-- The ledger row of a sold line: who earned it and at what rate.
select membership_id, rate_bp, base_amount from commission_ledger
where business_id = @business_id and source_key = @source_key;

-- name: RefundLinesForCommission :many
select rl.id, rl.order_line_id, rl.amount, rl.tax_amount
from refund_lines rl
where rl.business_id = @business_id and rl.refund_id = @refund_id
order by rl.id;

-- name: RefundOrderInfo :one
select o.tax_inclusive
from orders o where o.business_id = @business_id and o.id = @id;

-- name: ListGroups :many
select g.id, g.name, g.rate_bp, g.archived_at, g.created_at, g.updated_at,
       (select count(*) from commission_members m where m.business_id = g.business_id and m.group_id = g.id)::bigint as member_count,
       (select count(*) from commission_rules r where r.business_id = g.business_id and r.group_id = g.id)::bigint as rule_count
from commission_groups g
where g.business_id = @business_id and (@with_archived::bool or g.archived_at is null)
order by g.archived_at nulls first, lower(g.name), g.id;

-- name: GetGroup :one
select id, name, rate_bp, archived_at, created_at, updated_at from commission_groups
where business_id = @business_id and id = @id;

-- name: InsertGroup :exec
insert into commission_groups (id, business_id, name, rate_bp) values (@id, @business_id, @name, @rate_bp);

-- name: UpdateGroup :execrows
update commission_groups set name = @name, rate_bp = @rate_bp, archived_at = @archived_at, updated_at = now()
where business_id = @business_id and id = @id;

-- name: UpsertRule :one
-- One rate per group, scope and target. A second PUT changes the rate.
insert into commission_rules (id, business_id, group_id, scope, target_id, rate_bp)
values (@id, @business_id, @group_id, @scope, @target_id, @rate_bp)
on conflict (business_id, group_id, scope, target_id) do update set rate_bp = excluded.rate_bp
returning id, group_id, scope, target_id, rate_bp, created_at;

-- name: DeleteRule :execrows
delete from commission_rules where business_id = @business_id and group_id = @group_id and id = @id;

-- name: CategoryName :one
-- Today's name of a category; no row when it does not exist.
select name from categories where business_id = @business_id and id = @id;

-- name: ProductName :one
select name from products where business_id = @business_id and id = @id;

-- name: ListMembers :many
select m.id, m.membership_id, ms.display_name, ms.role, ms.status, m.group_id, g.name as group_name,
       m.valid_from, m.valid_to, m.created_at
from commission_members m
join commission_groups g on g.business_id = m.business_id and g.id = m.group_id
join memberships ms on ms.business_id = m.business_id and ms.id = m.membership_id
where m.business_id = @business_id and (sqlc.narg(group_id)::uuid is null or m.group_id = sqlc.narg(group_id)::uuid)
order by lower(ms.display_name), m.valid_from desc, m.id;

-- name: GetMember :one
select id, membership_id, group_id, valid_from, valid_to from commission_members
where business_id = @business_id and id = @id;

-- name: MembershipExists :one
select exists (select 1 from memberships where business_id = @business_id and id = @id)::bool;

-- name: OverlappingMembers :one
-- Another range of the same staff member that shares a day with [from, to] (to null = open ended).
select count(*)::bigint from commission_members m
where m.business_id = @business_id and m.membership_id = @membership_id and m.id <> @except_id
  and (@valid_to::date is null or m.valid_from <= @valid_to::date)
  and (m.valid_to is null or m.valid_to >= @valid_from::date);

-- name: InsertMember :exec
insert into commission_members (id, business_id, membership_id, group_id, valid_from, valid_to)
values (@id, @business_id, @membership_id, @group_id, @valid_from, @valid_to);

-- name: UpdateMember :execrows
update commission_members set group_id = @group_id, valid_from = @valid_from, valid_to = @valid_to
where business_id = @business_id and id = @id;

-- name: DeleteMember :execrows
delete from commission_members where business_id = @business_id and id = @id;

-- name: Timezone :one
select timezone from businesses where id = @business_id;

-- name: ReportByStaff :many
-- Per staff member over local dates [from, to] (inclusive), at the outlets asked (null = all): the net
-- base and commission of sales, of refunds (negative), and their sum. Dates are the business time zone.
select l.membership_id, ms.display_name, ms.role, ms.status,
       coalesce(sum(l.base_amount) filter (where l.refund_id is null), 0)::bigint as sales_base,
       coalesce(sum(l.base_amount) filter (where l.refund_id is not null), 0)::bigint as refund_base,
       coalesce(sum(l.amount) filter (where l.refund_id is null), 0)::bigint as earned,
       coalesce(sum(l.amount) filter (where l.refund_id is not null), 0)::bigint as taken_back,
       coalesce(sum(l.amount), 0)::bigint as commission,
       count(distinct l.order_id) filter (where l.refund_id is null)::bigint as order_count
from commission_ledger l
join memberships ms on ms.business_id = l.business_id and ms.id = l.membership_id
join businesses b on b.id = l.business_id
where l.business_id = @business_id
  and (l.occurred_at at time zone b.timezone)::date between @from_date::date and @to_date::date
  and (sqlc.narg(outlet_ids)::uuid[] is null or l.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
  and (sqlc.narg(membership_id)::uuid is null or l.membership_id = sqlc.narg(membership_id)::uuid)
group by l.membership_id, ms.display_name, ms.role, ms.status
order by lower(ms.display_name), l.membership_id;

-- name: ReportDetail :many
-- The ledger rows behind a report, oldest first (for the export and the detail view). Limited by the caller.
select l.id, l.membership_id, ms.display_name, l.order_id, o.number as order_number, l.refund_id,
       l.base_amount, l.rate_bp, l.amount, l.occurred_at,
       (l.occurred_at at time zone b.timezone)::date as local_date,
       pv.product_id, coalesce(p.name, '')::text as product_name
from commission_ledger l
join memberships ms on ms.business_id = l.business_id and ms.id = l.membership_id
join businesses b on b.id = l.business_id
join orders o on o.business_id = l.business_id and o.id = l.order_id
join order_lines ol on ol.business_id = l.business_id and ol.id = l.order_line_id
join product_variants pv on pv.business_id = ol.business_id and pv.id = ol.variant_id
left join products p on p.business_id = pv.business_id and p.id = pv.product_id
where l.business_id = @business_id
  and (l.occurred_at at time zone b.timezone)::date between @from_date::date and @to_date::date
  and (sqlc.narg(outlet_ids)::uuid[] is null or l.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
  and (sqlc.narg(membership_id)::uuid is null or l.membership_id = sqlc.narg(membership_id)::uuid)
order by l.occurred_at, l.id
limit @max_rows;

-- name: InsertAuditLog :exec
insert into audit_log (business_id, actor_membership_id, actor_user_id, action, target_type, target_id, data)
values (@business_id, @actor_membership_id, @actor_user_id, @action, @target_type, @target_id, @data);

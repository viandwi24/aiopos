-- Module staff.commission, advanced part (PAR-09): monthly tiers, staff per line, payouts.

-- name: ListTiers :many
-- The tiers of the version valid on @month_first: the latest version of the group starting on or before that
-- month. A version with no tier rows (an empty set) yields nothing.
select t.id, t.group_id, t.min_base, t.bonus_rate_bp from commission_tiers t
where t.business_id = @business_id and t.group_id = @group_id
  and t.effective_from = (
      select max(s.effective_from) from commission_tier_sets s
      where s.business_id = @business_id and s.group_id = @group_id and s.effective_from <= @month_first::date)
order by t.min_base;

-- name: ListCurrentTiers :many
-- What the admin screen shows: the latest version, whatever its month.
select t.id, t.group_id, t.min_base, t.bonus_rate_bp from commission_tiers t
where t.business_id = @business_id and t.group_id = @group_id
  and t.effective_from = (select max(s.effective_from) from commission_tier_sets s where s.business_id = @business_id and s.group_id = @group_id)
order by t.min_base;

-- name: DeleteTiersOfVersion :exec
-- Re-editing inside the month a version starts replaces that version; older versions are never touched.
delete from commission_tiers where business_id = @business_id and group_id = @group_id and effective_from = @effective_from;

-- name: UpsertTierSet :exec
insert into commission_tier_sets (id, business_id, group_id, effective_from)
values (@id, @business_id, @group_id, @effective_from)
on conflict (business_id, group_id, effective_from) do nothing;

-- name: InsertTier :exec
insert into commission_tiers (id, business_id, group_id, min_base, bonus_rate_bp, effective_from)
values (@id, @business_id, @group_id, @min_base, @bonus_rate_bp, @effective_from);

-- name: LockPayout :one
-- Serialises concurrent corrections of one payout (review finding 2).
select id from commission_payouts where business_id = @business_id and id = @id for update;

-- name: InsertLineStaff :execrows
-- One staff member per order line; a repeat of the same line changes nothing.
insert into commission_line_staff (id, business_id, order_id, order_line_id, membership_id, created_by)
values (@id, @business_id, @order_id, @order_line_id, @membership_id, @created_by)
on conflict (business_id, order_line_id) do nothing;

-- name: LineStaffOfOrder :many
select order_line_id, membership_id from commission_line_staff
where business_id = @business_id and order_id = @order_id;

-- name: LineStaffOfLine :one
select membership_id from commission_line_staff where business_id = @business_id and order_line_id = @order_line_id;

-- name: OrderForLineStaff :one
select outlet_id from orders where business_id = @business_id and id = @id;

-- name: LineForStaff :one
-- A line of the order with the product and category the rules look at.
select l.id, l.category_id, v.product_id
from order_lines l
join product_variants v on v.business_id = l.business_id and v.id = l.variant_id
where l.business_id = @business_id and l.id = @id and l.order_id = @order_id;

-- name: SaleRowsOfLine :many
-- Every ledger row that moved the commission of a sold line: the sale and, when the staff member was changed
-- after the sale was counted, the take-back and the new credit.
select source_key, membership_id, rate_bp, base_amount, amount, occurred_at, outlet_id
from commission_ledger
where business_id = @business_id and order_line_id = @order_line_id and refund_id is null
order by occurred_at, source_key;

-- name: MonthByStaff :many
-- Net base and commission of every staff member over the local days [first, last], all outlets given.
select l.membership_id, ms.display_name, ms.role, ms.status,
       coalesce(sum(l.base_amount), 0)::bigint as base,
       coalesce(sum(l.amount), 0)::bigint as commission
from commission_ledger l
join memberships ms on ms.business_id = l.business_id and ms.id = l.membership_id
join businesses b on b.id = l.business_id
where l.business_id = @business_id
  and (l.occurred_at at time zone b.timezone)::date between @first_day::date and @last_day::date
group by l.membership_id, ms.display_name, ms.role, ms.status;

-- name: PaidByStaff :many
-- Net payouts of a month per staff member (a take-back is a negative row).
select p.membership_id, ms.display_name, ms.role, ms.status, coalesce(sum(p.amount), 0)::bigint as paid
from commission_payouts p
join memberships ms on ms.business_id = p.business_id and ms.id = p.membership_id
where p.business_id = @business_id and p.period = @period::date
group by p.membership_id, ms.display_name, ms.role, ms.status;

-- name: ListPayouts :many
select p.id, p.membership_id, ms.display_name, p.period, p.amount, p.paid_on, p.note, p.reverses_id, p.created_at
from commission_payouts p
join memberships ms on ms.business_id = p.business_id and ms.id = p.membership_id
where p.business_id = @business_id
  and (sqlc.narg(period)::date is null or p.period = sqlc.narg(period)::date)
  and (sqlc.narg(membership_id)::uuid is null or p.membership_id = sqlc.narg(membership_id)::uuid)
order by p.paid_on desc, p.created_at desc, p.id
limit 500;

-- name: GetPayout :one
select id, membership_id, period, amount, reverses_id from commission_payouts
where business_id = @business_id and id = @id;

-- name: ReversedOfPayout :one
select coalesce(-sum(amount), 0)::bigint from commission_payouts where business_id = @business_id and reverses_id = @id;

-- name: InsertPayout :exec
insert into commission_payouts (id, business_id, membership_id, period, amount, paid_on, note, reverses_id, created_by)
values (@id, @business_id, @membership_id, @period, @amount, @paid_on, @note, @reverses_id, @created_by);

-- name: GroupNameOf :one
select name from commission_groups where business_id = @business_id and id = @id;

-- name: MembershipName :one
select display_name from memberships where business_id = @business_id and id = @id;

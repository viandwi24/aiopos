-- Simple finance (PAR-03, docs/specs/finance.md): categories, entries and the figures of the profit and
-- loss report. Entries are never updated or deleted; a reversal is a row with voids_entry_id that counts
-- as minus its amount. outlet_ids null = every outlet and the business-wide entries (outlet_id null); a
-- list keeps only entries of those outlets (an empty list matches none).

-- name: ListFinanceCategories :many
select id, name, kind, (archived_at is not null)::boolean as archived
from finance_categories
where business_id = @business_id
  and (@include_archived::boolean or archived_at is null)
order by kind desc, (archived_at is not null), lower(name), id;

-- name: GetFinanceCategory :one
select id, name, kind, (archived_at is not null)::boolean as archived
from finance_categories
where business_id = @business_id and id = @id;

-- name: InsertFinanceCategory :one
insert into finance_categories (id, business_id, name, kind)
values (@id, @business_id, @name, @kind)
on conflict do nothing
returning id;

-- name: InsertFinanceEntry :one
-- A row with the same id is a replay: nothing is written and no row comes back.
insert into finance_entries (id, business_id, outlet_id, kind, category_id, amount, occurred_on, note, created_by, voids_entry_id)
values (@id, @business_id, @outlet_id, @kind, @category_id, @amount, @occurred_on, @note, @created_by, @voids_entry_id)
on conflict (business_id, id) do nothing
returning id;

-- name: GetFinanceEntry :one
select e.id, e.outlet_id, coalesce(o.name, '')::text as outlet_name, e.kind, e.category_id, c.name as category_name,
       e.amount, e.occurred_on, e.note, e.created_by, coalesce(m.display_name, '')::text as created_by_name,
       e.voids_entry_id, e.created_at,
       v.id as voided_by_entry_id
from finance_entries e
left join finance_entries v on v.business_id = e.business_id and v.voids_entry_id = e.id
join finance_categories c on c.business_id = e.business_id and c.id = e.category_id
left join outlets o on o.business_id = e.business_id and o.id = e.outlet_id
left join memberships m on m.business_id = e.business_id and m.id = e.created_by
where e.business_id = @business_id and e.id = @id;

-- name: ListFinanceEntries :many
-- Newest day first, then newest id (UUIDv7 follows time). cursor_day and cursor_id: the last row of the
-- previous page. voided_by_entry_id is set on an entry that has been reversed.
select e.id, e.outlet_id, coalesce(o.name, '')::text as outlet_name, e.kind, e.category_id, c.name as category_name,
       e.amount, e.occurred_on, e.note, e.created_by, coalesce(m.display_name, '')::text as created_by_name,
       e.voids_entry_id, e.created_at,
       v.id as voided_by_entry_id
from finance_entries e
left join finance_entries v on v.business_id = e.business_id and v.voids_entry_id = e.id
join finance_categories c on c.business_id = e.business_id and c.id = e.category_id
left join outlets o on o.business_id = e.business_id and o.id = e.outlet_id
left join memberships m on m.business_id = e.business_id and m.id = e.created_by
where e.business_id = @business_id
  and e.occurred_on >= @from_day and e.occurred_on <= @to_day
  and (sqlc.narg(outlet_ids)::uuid[] is null or e.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
  and (sqlc.narg(kind)::text is null or e.kind = sqlc.narg(kind)::text)
  and (sqlc.narg(category_id)::uuid is null or e.category_id = sqlc.narg(category_id)::uuid)
  and (sqlc.narg(cursor_day)::date is null or (e.occurred_on, e.id) < (sqlc.narg(cursor_day)::date, sqlc.narg(cursor_id)::uuid))
order by e.occurred_on desc, e.id desc
limit @max_rows;

-- name: FinanceByCategory :many
-- Net per category of the range: entries minus their reversals.
select c.id as category_id, c.name as category_name, e.kind,
       coalesce(sum(case when e.voids_entry_id is null then e.amount else -e.amount end), 0)::bigint as net,
       count(*)::bigint as entry_count
from finance_entries e
join finance_categories c on c.business_id = e.business_id and c.id = e.category_id
where e.business_id = @business_id
  and e.occurred_on >= @from_day and e.occurred_on <= @to_day
  and (sqlc.narg(outlet_ids)::uuid[] is null or e.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
group by c.id, c.name, e.kind
order by e.kind desc, 4 desc, c.name, c.id;

-- name: CostOfGoodsSold :one
-- The cost of the lines sold in [from_ts, to_ts) that had a cost, minus the cost of those given back by
-- refunds of the range. Same orders, outlets and refund rules as SalesTotals and ProductSales
-- (standard.sql), so net sales minus this minus the sales of lines without a cost is gross profit.
with picked as (
    select o.id
    from orders o
    where o.business_id = @business_id
      and o.status in ('paid', 'partially_refunded', 'refunded')
      and o.closed_at >= @from_ts and o.closed_at < @to_ts
      and (sqlc.narg(outlet_ids)::uuid[] is null or o.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
), sold as (
    select coalesce(sum(round(l.cost_snapshot * l.qty)), 0) as v
    from order_lines l
    where l.business_id = @business_id and l.status = 'active' and l.cost_snapshot is not null
      and l.order_id in (select id from picked)
), given_back as (
    select coalesce(sum(round(ol.cost_snapshot * rl.qty)), 0) as v
    from refund_lines rl
    join refunds r on r.business_id = rl.business_id and r.id = rl.refund_id
    join order_lines ol on ol.business_id = rl.business_id and ol.id = rl.order_line_id
    where rl.business_id = @business_id and ol.cost_snapshot is not null
      and r.created_at >= @from_ts and r.created_at < @to_ts
      and (sqlc.narg(outlet_ids)::uuid[] is null or r.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
)
select ((select v from sold) - (select v from given_back))::bigint as cogs;

-- name: StockValueRows :many
-- One row per tracked, not archived variant and outlet with a balance row: on_hand times cost. A variant
-- without a cost is listed with has_cost false and counts for nothing. A negative balance is listed
-- and counts as it is (it lowers the total), so the total equals the sum of the rows.
select b.outlet_id, o.name as outlet_name, v.id as variant_id, v.product_id, p.name as product_name,
       v.name as variant_name, v.sku, b.on_hand::text as on_hand, v.cost, (v.cost is not null)::boolean as has_cost,
       case when v.cost is null then 0 else round(b.on_hand * v.cost) end::bigint as value
from stock_balances b
join product_variants v on v.business_id = b.business_id and v.id = b.variant_id
join products p on p.business_id = v.business_id and p.id = v.product_id
join outlets o on o.business_id = b.business_id and o.id = b.outlet_id
where b.business_id = @business_id
  and v.archived_at is null and p.archived_at is null and p.track_stock and o.archived_at is null
  and (sqlc.narg(outlet_ids)::uuid[] is null or b.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
order by p.name, v.name, o.name, v.id;

-- name: InsertFinanceAudit :exec
insert into audit_log (business_id, actor_membership_id, action, target_type, target_id, data)
values (@business_id, @actor_membership_id, @action, @target_type, @target_id, @data);

-- name: SalesWithoutCost :one
-- Net sales (value minus the tax inside the price, minus refunds) of the lines that have no cost, summed
-- exactly and rounded once, so the figure never drifts by per-variant rounding. Same orders, outlets,
-- tax attribution and refund rules as ProductSales (standard.sql); keep them equal.
with picked as (
    select o.id, o.tax_inclusive, o.tax_total
    from orders o
    where o.business_id = @business_id
      and o.status in ('paid', 'partially_refunded', 'refunded')
      and o.closed_at >= @from_ts and o.closed_at < @to_ts
      and (sqlc.narg(outlet_ids)::uuid[] is null or o.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
), sold as (
    select l.id, l.order_id, l.net, l.cost_snapshot, p.tax_inclusive, p.tax_total,
           case when bool_and(l.tax_exempt) over (partition by l.order_id) then l.net
                when l.tax_exempt then 0 else l.net end as w
    from order_lines l
    join picked p on p.id = l.order_id
    where l.business_id = @business_id and l.status = 'active'
), cum as (
    select sold.*,
           sum(w) over (partition by order_id order by id rows between unbounded preceding and current row) as cw,
           sum(w) over (partition by order_id) as tw,
           row_number() over (partition by order_id order by id) as rn
    from sold
), sold_nocost as (
    select coalesce(sum(net - case when not tax_inclusive then 0
                                   when tw > 0 then tax_total * cw / tw - tax_total * (cw - w) / tw
                                   when rn = 1 then tax_total
                                   else 0 end), 0) as v
    from cum
    where cost_snapshot is null
), refunded_nocost as (
    select coalesce(sum(rl.amount - case when o.tax_inclusive then rl.tax_amount else 0 end), 0) as v
    from refund_lines rl
    join refunds r on r.business_id = rl.business_id and r.id = rl.refund_id
    join order_lines ol on ol.business_id = rl.business_id and ol.id = rl.order_line_id
    join orders o on o.business_id = r.business_id and o.id = r.order_id
    where rl.business_id = @business_id and ol.cost_snapshot is null
      and r.created_at >= @from_ts and r.created_at < @to_ts
      and (sqlc.narg(outlet_ids)::uuid[] is null or r.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
)
select round((select v from sold_nocost) - (select v from refunded_nocost))::bigint as sales_without_cost;

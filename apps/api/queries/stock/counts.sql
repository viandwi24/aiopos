-- Stock counts, opname (CORE-29 rule 2). Always inside tenant.Tx.

-- name: InsertCount :execrows
insert into stock_counts (id, business_id, outlet_id, status, started_at, created_by, note)
values (@id, @business_id, @outlet_id, 'draft', @started_at, @created_by, sqlc.narg('note'))
on conflict do nothing;

-- name: DraftCountOfOutlet :one
select id from stock_counts where business_id = @business_id and outlet_id = @outlet_id and status = 'draft';

-- name: GetCount :one
select c.id, c.outlet_id, o.name as outlet_name, c.status, c.started_at, c.completed_at,
       coalesce(c.note, '') as note, c.created_by, coalesce(m.display_name, '') as created_by_name,
       c.closed_by, coalesce(mc.display_name, '') as closed_by_name,
       (select count(*) from stock_count_lines l where l.business_id = c.business_id and l.stock_count_id = c.id)::int as line_count
from stock_counts c
join outlets o on o.business_id = c.business_id and o.id = c.outlet_id
left join memberships m on m.business_id = c.business_id and m.id = c.created_by
left join memberships mc on mc.business_id = c.business_id and mc.id = c.closed_by
where c.business_id = @business_id and c.id = @id;

-- name: LockCount :one
select id, outlet_id, status, started_at from stock_counts
where business_id = @business_id and id = @id
for update;

-- name: ListCounts :many
select c.id, c.outlet_id, o.name as outlet_name, c.status, c.started_at, c.completed_at,
       coalesce(c.note, '') as note, c.created_by, coalesce(m.display_name, '') as created_by_name,
       c.closed_by, coalesce(mc.display_name, '') as closed_by_name,
       (select count(*) from stock_count_lines l where l.business_id = c.business_id and l.stock_count_id = c.id)::int as line_count
from stock_counts c
join outlets o on o.business_id = c.business_id and o.id = c.outlet_id
left join memberships m on m.business_id = c.business_id and m.id = c.created_by
left join memberships mc on mc.business_id = c.business_id and mc.id = c.closed_by
where c.business_id = @business_id
  and (sqlc.narg('outlet_ids')::uuid[] is null or c.outlet_id = any(sqlc.narg('outlet_ids')::uuid[]))
  and (sqlc.narg('status')::text is null or c.status = sqlc.narg('status')::text)
order by c.started_at desc, c.id desc
limit @lim offset @off;

-- name: UpsertCountLine :exec
insert into stock_count_lines (business_id, stock_count_id, variant_id, counted_qty, counted_by, updated_at)
values (@business_id, @stock_count_id, @variant_id, (sqlc.arg('counted_qty')::text)::numeric, @counted_by, now())
on conflict (stock_count_id, variant_id)
do update set counted_qty = excluded.counted_qty, counted_by = excluded.counted_by, updated_at = now();

-- name: RemoveCountLine :exec
-- A line typed by mistake leaves a draft count; a finished count keeps its lines (checked by the caller).
delete from stock_count_lines where business_id = @business_id and stock_count_id = @stock_count_id and variant_id = @variant_id;

-- name: CountLines :many
-- Lines with what the ledger said at the start of the count (movements up to started_at): sales
-- after the start are not part of the difference (CORE-29 rule 2). Once finished, the stored
-- system_qty_at_start is what was used.
select l.variant_id, p.name as product_name, v.name as variant_name, v.sku,
       l.counted_qty::text as counted_qty,
       coalesce(l.system_qty_at_start, (
           select coalesce(sum(s.qty_delta), 0) from stock_movements s
           where s.business_id = l.business_id and s.outlet_id = c.outlet_id and s.variant_id = l.variant_id
             and s.created_at <= c.started_at and not (s.reason = 'opname' and s.ref_id = c.id)))::text as system_qty,
       (l.counted_qty - coalesce(l.system_qty_at_start, (
           select coalesce(sum(s.qty_delta), 0) from stock_movements s
           where s.business_id = l.business_id and s.outlet_id = c.outlet_id and s.variant_id = l.variant_id
             and s.created_at <= c.started_at and not (s.reason = 'opname' and s.ref_id = c.id))))::text as difference,
       l.counted_by, coalesce(m.display_name, '') as counted_by_name, l.updated_at
from stock_count_lines l
join stock_counts c on c.business_id = l.business_id and c.id = l.stock_count_id
join product_variants v on v.business_id = l.business_id and v.id = l.variant_id
join products p on p.business_id = v.business_id and p.id = v.product_id
left join memberships m on m.business_id = l.business_id and m.id = l.counted_by
where l.business_id = @business_id and l.stock_count_id = @stock_count_id
order by p.name, v.sort, v.name, v.id;

-- name: SetLineSystemQty :exec
update stock_count_lines set system_qty_at_start = (sqlc.arg('system_qty')::text)::numeric
where business_id = @business_id and stock_count_id = @stock_count_id and variant_id = @variant_id;

-- name: CloseCount :exec
update stock_counts set status = @status, completed_at = now(), closed_by = @closed_by
where business_id = @business_id and id = @id and status = 'draft';

-- name: LockCountsFrom :many
-- Draft and completed counts of an outlet that started at or after a moment, locked for share
-- before a sale, void or refund movement dated at that moment is written. Finishing a count locks
-- it for update before it reads the ledger, so either the count sees the movement, or the movement
-- sees the count completed and is cancelled for it (FinishedCountCovering).
select id from stock_counts
where business_id = @business_id and outlet_id = @outlet_id and status in ('draft', 'completed')
  and started_at >= @at
order by id
for share;

-- name: FinishedCountCovering :one
-- The earliest completed count of the outlet that counted the variant and started at or after a
-- moment: a movement dated at that moment and written now was not part of its system quantity, while
-- the shelf it counted already showed it.
select c.id, c.started_at from stock_counts c
where c.business_id = @business_id and c.outlet_id = @outlet_id and c.status = 'completed'
  and c.started_at >= @at
  and exists (select 1 from stock_count_lines l
              where l.business_id = c.business_id and l.stock_count_id = c.id and l.variant_id = @variant_id)
order by c.started_at, c.id
limit 1;

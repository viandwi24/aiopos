-- Stock reads for the admin (CORE-28): levels per outlet and the movement history.

-- name: ListLevels :many
-- Every tracked, unarchived variant in every outlet of the filter, with its balance (0 when no
-- movement exists yet). low: at or below the minimum; negative: below zero (CORE-28 rule 3).
select v.id as variant_id, p.id as product_id, p.category_id, p.name as product_name, v.name as variant_name, v.sku,
       o.id as outlet_id, o.name as outlet_name,
       coalesce(b.on_hand, 0)::text as on_hand,
       coalesce(v.min_stock::text, '')::text as min_stock,
       (v.min_stock is not null and coalesce(b.on_hand, 0) <= v.min_stock)::boolean as low,
       (coalesce(b.on_hand, 0) < 0)::boolean as negative,
       b.updated_at
from products p
join product_variants v on v.business_id = p.business_id and v.product_id = p.id
join outlets o on o.business_id = p.business_id
left join stock_balances b on b.business_id = p.business_id and b.outlet_id = o.id and b.variant_id = v.id
where p.business_id = @business_id and p.track_stock
  and p.archived_at is null and v.archived_at is null and o.archived_at is null
  and (sqlc.narg('outlet_ids')::uuid[] is null or o.id = any(sqlc.narg('outlet_ids')::uuid[]))
  and (sqlc.narg('variant_id')::uuid is null or v.id = sqlc.narg('variant_id')::uuid)
  and (sqlc.narg('category_id')::uuid is null or p.category_id = sqlc.narg('category_id')::uuid)
  and (sqlc.narg('search')::text is null
       or p.name ilike '%' || sqlc.narg('search')::text || '%'
       or v.name ilike '%' || sqlc.narg('search')::text || '%'
       or v.sku ilike '%' || sqlc.narg('search')::text || '%')
  and (not @alerts_only::boolean
       or coalesce(b.on_hand, 0) < 0
       or (v.min_stock is not null and coalesce(b.on_hand, 0) <= v.min_stock))
order by p.name, p.id, v.sort, v.name, v.id, o.name, o.id
limit @lim offset @off;

-- name: ListMovements :many
-- The history, newest first, with who did it and what it refers to (CORE-28 rule 5). Keyset
-- pagination on (created_at, id).
select s.id, s.outlet_id, o.name as outlet_name, s.variant_id, p.name as product_name, v.name as variant_name, v.sku,
       s.qty_delta::text as qty_delta, s.reason, coalesce(s.adjust_reason, '') as adjust_reason,
       coalesce(s.ref_type, '') as ref_type, s.ref_id, s.ref_line_id,
       coalesce(ro.number, rfo.number, tr.number, '') as ref_number,
       coalesce(s.note, '') as note, s.created_by, coalesce(m.display_name, '') as actor_name,
       s.device_id, coalesce(d.name, '') as device_name, s.created_at, s.recorded_at
from stock_movements s
join outlets o on o.business_id = s.business_id and o.id = s.outlet_id
join product_variants v on v.business_id = s.business_id and v.id = s.variant_id
join products p on p.business_id = v.business_id and p.id = v.product_id
left join memberships m on m.business_id = s.business_id and m.id = s.created_by
left join devices d on d.business_id = s.business_id and d.id = s.device_id
left join orders ro on s.ref_type = 'order' and ro.business_id = s.business_id and ro.id = s.ref_id
left join refunds rf on s.ref_type = 'refund' and rf.business_id = s.business_id and rf.id = s.ref_id
left join orders rfo on rfo.business_id = rf.business_id and rfo.id = rf.order_id
left join stock_transfers tr on s.ref_type = 'transfer' and tr.business_id = s.business_id and tr.id = s.ref_id
where s.business_id = @business_id
  and (sqlc.narg('outlet_ids')::uuid[] is null or s.outlet_id = any(sqlc.narg('outlet_ids')::uuid[]))
  and (sqlc.narg('variant_id')::uuid is null or s.variant_id = sqlc.narg('variant_id')::uuid)
  and (sqlc.narg('reason')::text is null or s.reason = sqlc.narg('reason')::text)
  and (sqlc.narg('search')::text is null
       or p.name ilike '%' || sqlc.narg('search')::text || '%'
       or v.name ilike '%' || sqlc.narg('search')::text || '%'
       or v.sku ilike '%' || sqlc.narg('search')::text || '%')
  and (sqlc.narg('id')::uuid is null or s.id = sqlc.narg('id')::uuid)
  and (sqlc.narg('before_at')::timestamptz is null
       or (s.created_at, s.id) < (sqlc.narg('before_at')::timestamptz, sqlc.narg('before_id')::uuid))
order by s.created_at desc, s.id desc
limit @lim;

-- name: BalanceAt :one
-- What the ledger said for a variant in an outlet at a moment (movements up to and including it).
select coalesce(sum(qty_delta), 0)::text as on_hand
from stock_movements
where business_id = @business_id and outlet_id = @outlet_id and variant_id = @variant_id and created_at <= @at;

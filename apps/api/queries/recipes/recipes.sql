-- Module fnb.recipes (MOD-03). Every query runs inside a tenant transaction (row level security
-- decides the business; business_id is still passed so the keys and the plan stay tight).
-- Quantities are whole numbers of g, ml or pcs; cost is rupiah per 1000 units.

-- name: InsertIngredient :one
insert into fnb_ingredients (id, business_id, name, unit, cost_per_k, min_qty)
values (@id, @business_id, @name, @unit, @cost_per_k, @min_qty)
on conflict (id) do nothing
returning *;

-- name: GetIngredient :one
select * from fnb_ingredients where business_id = @business_id and id = @id;

-- name: LockIngredient :one
-- The row lock serializes movements of one ingredient (receive, count, sale) so a count reads a
-- stable balance.
select * from fnb_ingredients where business_id = @business_id and id = @id for update;

-- name: ListIngredients :many
select * from fnb_ingredients
where business_id = @business_id
  and (@include_archived::boolean or archived_at is null)
order by lower(name), id;

-- name: UpdateIngredient :one
update fnb_ingredients
set name = coalesce(sqlc.narg('name'), name),
    cost_per_k = coalesce(sqlc.narg('cost_per_k')::bigint, cost_per_k),
    min_qty = coalesce(sqlc.narg('min_qty')::bigint, min_qty),
    archived_at = case when sqlc.narg('archived')::boolean is null then archived_at
                       when sqlc.narg('archived')::boolean then coalesce(archived_at, now())
                       else null end,
    updated_at = now()
where business_id = @business_id and id = @id
returning *;

-- name: AddOnHand :exec
update fnb_ingredients set on_hand = on_hand + @delta, updated_at = now()
where business_id = @business_id and id = @id;

-- name: InsertMovement :one
-- One movement; a second write with the same id or the same source line writes nothing.
insert into fnb_ingredient_movements
    (id, business_id, ingredient_id, outlet_id, qty_delta, reason, ref_type, ref_id, ref_line_id, note, created_by, created_at)
values (@id, @business_id, @ingredient_id, sqlc.narg('outlet_id'), @qty_delta, @reason, sqlc.narg('ref_type'),
        sqlc.narg('ref_id'), sqlc.narg('ref_line_id'), sqlc.narg('note'), sqlc.narg('created_by'), @created_at)
on conflict do nothing
returning id;

-- name: GetMovement :one
select * from fnb_ingredient_movements where business_id = @business_id and id = @id;

-- name: ListMovements :many
select m.*, i.name as ingredient_name, i.unit as ingredient_unit
from fnb_ingredient_movements m
join fnb_ingredients i on i.business_id = m.business_id and i.id = m.ingredient_id
where m.business_id = @business_id
  and (sqlc.narg('ingredient_id')::uuid is null or m.ingredient_id = sqlc.narg('ingredient_id')::uuid)
order by m.created_at desc, m.id desc
limit @row_limit offset @row_offset;

-- name: RecipeOf :many
select r.ingredient_id, r.qty, i.name, i.unit, i.cost_per_k, i.archived_at
from fnb_recipes r
join fnb_ingredients i on i.business_id = r.business_id and i.id = r.ingredient_id
where r.business_id = @business_id and r.variant_id = @variant_id
order by lower(i.name), i.id;

-- name: VariantExists :one
select exists (select 1 from product_variants where business_id = @business_id and id = @id);

-- name: ClearRecipe :exec
delete from fnb_recipes where business_id = @business_id and variant_id = @variant_id;

-- name: InsertRecipeLine :exec
insert into fnb_recipes (business_id, variant_id, ingredient_id, qty)
values (@business_id, @variant_id, @ingredient_id, @qty);

-- name: HppRows :many
-- One row per unarchived variant. hpp is rupiah: the cost of the whole recipe (qty x cost per 1000,
-- summed first) rounded half up once. 0 when the variant has no recipe (ingredient_count tells).
select v.id as variant_id, p.id as product_id, p.name as product_name, v.name as variant_name, v.sku,
       v.price, count(r.ingredient_id)::bigint as ingredient_count,
       coalesce(floor((sum(r.qty * i.cost_per_k) + 500) / 1000), 0)::bigint as hpp
from product_variants v
join products p on p.business_id = v.business_id and p.id = v.product_id
left join fnb_recipes r on r.business_id = v.business_id and r.variant_id = v.id
left join fnb_ingredients i on i.business_id = r.business_id and i.id = r.ingredient_id
where v.business_id = @business_id and v.archived_at is null
group by v.id, p.id
order by lower(p.name), lower(v.name), v.id;

-- Reads of the core sales tables, for the event subscriber (same schema, same business).

-- name: OrderOutlet :one
select outlet_id from orders where business_id = @business_id and id = @id;

-- name: SaleLinesWithRecipe :many
-- Active lines of a paid order whose variant has a recipe, one row per ingredient.
select l.id as line_id, l.qty::text as line_qty, r.ingredient_id, r.qty as recipe_qty
from order_lines l
join fnb_recipes r on r.business_id = l.business_id and r.variant_id = l.variant_id
where l.business_id = @business_id and l.order_id = @order_id and l.status = 'active'
order by l.created_at, l.id, r.ingredient_id;

-- name: VoidedLinesConsumed :many
-- Voided lines of an order that consumed ingredients: each gives its consumption back once.
select m.ref_line_id as line_id, m.ingredient_id, m.outlet_id, (-m.qty_delta)::bigint as qty
from order_lines l
join fnb_ingredient_movements m on m.business_id = l.business_id and m.reason = 'consume' and m.ref_line_id = l.id
where l.business_id = @business_id and l.order_id = @order_id and l.status = 'voided'
order by l.created_at, l.id, m.ingredient_id;

-- name: RefundRestock :one
select id, order_id, restock from refunds where business_id = @business_id and id = @id;

-- name: RefundLinesConsumed :many
-- Refunded lines whose sale consumed ingredients. returned is what earlier refunds of the same
-- order line already gave back, so the total never passes what was consumed.
select rl.id as refund_line_id, rl.qty::text as refund_qty, l.qty::text as line_qty, m.ingredient_id, m.outlet_id,
       (-m.qty_delta)::bigint as consumed,
       coalesce((select sum(m2.qty_delta) from fnb_ingredient_movements m2
                 join refund_lines rl2 on rl2.business_id = m2.business_id and rl2.id = m2.ref_line_id
                 where m2.business_id = m.business_id and m2.reason = 'refund_return'
                   and m2.ingredient_id = m.ingredient_id and rl2.order_line_id = rl.order_line_id
                   and rl2.id <> rl.id), 0)::bigint as returned
from refund_lines rl
join order_lines l on l.business_id = rl.business_id and l.id = rl.order_line_id
join fnb_ingredient_movements m on m.business_id = rl.business_id and m.reason = 'consume' and m.ref_line_id = rl.order_line_id
where rl.business_id = @business_id and rl.refund_id = @refund_id
order by rl.id, m.ingredient_id;

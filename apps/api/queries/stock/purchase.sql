-- Purchase receipts of the module inventory.purchasing (MOD-07): the cost of a variant follows the
-- last purchase when the receipt asks for it. The cost never reaches a device (catalog/sync.go).

-- name: SetVariantCost :exec
update product_variants set cost = @cost, updated_at = now()
where business_id = @business_id and id = @id;

-- name: PurchaseCostBasis :many
-- What the module inventory.purchasing needs to average a cost: the cost now and the quantity on hand in
-- every outlet, in thousandths (stock_balances.on_hand has three decimals).
select v.id as variant_id, v.cost,
       (coalesce((select sum(b.on_hand) from stock_balances b
                  where b.business_id = v.business_id and b.variant_id = v.id), 0) * 1000)::bigint as on_hand_milli
from product_variants v
where v.business_id = @business_id and v.id = any(@ids::uuid[]);

-- name: LockOnHandMilli :one
-- On hand of one variant in one outlet, in thousandths, with the balance row locked. No row = nothing on hand.
select (on_hand * 1000)::bigint as milli
from stock_balances
where business_id = @business_id and outlet_id = @outlet_id and variant_id = @variant_id
for update;

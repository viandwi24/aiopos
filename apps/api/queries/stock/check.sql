-- The daily stock balance check (ADR-0008): stock_balances must equal the sum of stock_movements.

-- name: ScanBusinessIDs :many
-- Every business that is not deleted, ids only, through the SECURITY DEFINER function of
-- 0025_business_scan.sql (pos_app cannot read the businesses of others any other way).
select scan_business_ids()::uuid as id;

-- name: BalanceMismatches :many
-- Pairs (outlet, variant) whose stored balance differs from the sum of its movements, a balance
-- without movements, or movements without a balance. Quantities as decimal text, never floats.
with sums as (
    select m.outlet_id, m.variant_id, sum(m.qty_delta) as total
    from stock_movements m
    where m.business_id = @business_id
    group by m.outlet_id, m.variant_id
), bal as (
    select sb.outlet_id, sb.variant_id, sb.on_hand
    from stock_balances sb
    where sb.business_id = @business_id
)
select coalesce(b.outlet_id, s.outlet_id)::uuid   as outlet_id,
       coalesce(b.variant_id, s.variant_id)::uuid as variant_id,
       coalesce(b.on_hand, 0)::text               as on_hand,
       coalesce(s.total, 0)::text                 as movements_total
from bal b
full join sums s on s.outlet_id = b.outlet_id and s.variant_id = b.variant_id
where coalesce(b.on_hand, 0) <> coalesce(s.total, 0)
order by 1, 2
limit @lim;

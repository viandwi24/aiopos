-- Price per outlet (PKG-01, docs/specs/catalog.md "Harga per outlet"): an optional override of the
-- variant's price. No row = the variant's own price. Always inside tenant.Tx.

-- name: OutletPricesForVariants :many
-- The overrides of one outlet for some variants: what a device of that outlet sells at.
select variant_id, price
from variant_outlet_prices
where business_id = @business_id and outlet_id = @outlet_id and variant_id = any(@variant_ids::uuid[]);

-- name: ListOutletPricesOfProduct :many
-- Every override of the variants of a product, with the outlet it applies to.
select p.variant_id, p.outlet_id, o.name as outlet_name, p.price, p.updated_at
from variant_outlet_prices p
join product_variants v on v.business_id = p.business_id and v.id = p.variant_id
join outlets o on o.business_id = p.business_id and o.id = p.outlet_id
where p.business_id = @business_id and v.product_id = @product_id
order by v.sort, v.id, o.name, o.id;

-- name: UpsertOutletPrice :exec
insert into variant_outlet_prices (business_id, outlet_id, variant_id, price, updated_by)
values (@business_id, @outlet_id, @variant_id, @price, sqlc.narg('updated_by'))
on conflict (business_id, outlet_id, variant_id)
do update set price = excluded.price, updated_by = excluded.updated_by, updated_at = now();

-- name: DeleteOutletPrice :execrows
delete from variant_outlet_prices
where business_id = @business_id and outlet_id = @outlet_id and variant_id = @variant_id;

-- name: OutletForPrice :one
select id, (archived_at is not null)::boolean as archived from outlets where business_id = @business_id and id = @id;

-- name: VariantOfProduct :one
select v.id, v.price from product_variants v
where v.business_id = @business_id and v.product_id = @product_id and v.id = @id;

-- name: InsertCatalogAudit :exec
insert into audit_log (business_id, actor_membership_id, actor_user_id, action, target_type, target_id, data)
values (@business_id, sqlc.narg('actor_membership_id'), sqlc.narg('actor_user_id'), @action, @target_type, @target_id, @data);

-- name: InsertOutletChange :exec
-- A change only the devices of one outlet need to pull (change_log.outlet_id). Write it late in the
-- transaction: the insert takes a per-business lock until commit.
insert into change_log (business_id, outlet_id, entity, entity_id, op)
values (@business_id, sqlc.narg('outlet_id'), @entity, @entity_id, @op);

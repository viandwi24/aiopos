-- PAR-18 Module sales.storefront, finishing batch (docs/specs/modules/sales-storefront.md). Expand only.
--
-- 1. storefront_orders.pricing: the copy of the business rates (taxes, fees, rounding rule) the goods total was quoted with,
--    in the shape of the cashier's Pricing block (like fnb_qr_orders.pay_pricing, 0059). The till prices the bill opened from
--    the order with this copy plus the shipping fee as a fee added after rounding, so the bill total always equals the order
--    total. Set when the order is made, never changed (the guard below). Null on orders made before this migration: the till
--    then prices them with its settings of the moment, as it did.
-- 2. storefront_stock_holds: stock reserved for an order between placement and the moment its bill at the till is closed
--    (cancelled, rejected, expired or paid). One row per order and variant; qty never changes; released_at is set once;
--    expires_at (null once the owner confirmed) bounds an order nobody confirms. A hold counts against the stock of the
--    shop's outlet while it is unreleased, unexpired and its bill (if any) is not closed.
-- 3. storefront_settings.latitude / longitude: the map point of the shop (G2), both or neither. The public page links to a
--    map search for it; no map SDK and no key.

alter table storefront_orders add column pricing jsonb check (pricing is null or jsonb_typeof(pricing) = 'object');

create or replace function storefront_orders_guard() returns trigger
    language plpgsql
    as $$
declare
    ro int;
    rn int;
begin
    if tg_op = 'DELETE' then
        raise exception 'storefront_orders tidak boleh dihapus';
    end if;
    if new.id <> old.id or new.business_id <> old.business_id or new.outlet_id <> old.outlet_id or new.code <> old.code
       or new.token_hash <> old.token_hash or new.fulfillment <> old.fulfillment or new.pay_method <> old.pay_method
       or new.goods_total <> old.goods_total or new.shipping_fee <> old.shipping_fee or new.total <> old.total
       or new.bill_id <> old.bill_id or new.created_at <> old.created_at
       or new.pricing is distinct from old.pricing then
        raise exception 'storefront_orders: nilai pesanan tidak boleh diubah';
    end if;
    if new.status <> old.status then
        if old.status in ('completed', 'cancelled', 'returned') then
            raise exception 'storefront_orders: status % sudah akhir', old.status;
        end if;
        if new.status not in ('cancelled', 'returned') then
            ro := array_position(array['awaiting_payment', 'confirmed', 'processing', 'shipped', 'delivered', 'completed'], old.status);
            rn := array_position(array['awaiting_payment', 'confirmed', 'processing', 'shipped', 'delivered', 'completed'], new.status);
            if rn <= ro then
                raise exception 'storefront_orders: status tidak boleh mundur (% ke %)', old.status, new.status;
            end if;
        end if;
    end if;
    return new;
end $$;

create table storefront_stock_holds (
    business_id uuid        not null references businesses (id),
    order_id    uuid        not null,
    variant_id  uuid        not null,
    outlet_id   uuid        not null,
    qty         int         not null check (qty >= 1),
    expires_at  timestamptz,
    released_at timestamptz,
    created_at  timestamptz not null default now(),
    primary key (business_id, order_id, variant_id),
    foreign key (business_id, order_id) references storefront_orders (business_id, id),
    foreign key (business_id, variant_id) references product_variants (business_id, id),
    foreign key (business_id, outlet_id) references outlets (business_id, id)
);
create index storefront_stock_holds_open on storefront_stock_holds (business_id, outlet_id, variant_id) where released_at is null;

-- A hold is never deleted; only released_at (once) and expires_at (set to null when the owner confirms, or renewed) change.
create function storefront_stock_holds_guard() returns trigger
    language plpgsql
    as $$
begin
    if tg_op = 'DELETE' then
        raise exception 'storefront_stock_holds tidak boleh dihapus';
    end if;
    if new.business_id <> old.business_id or new.order_id <> old.order_id or new.variant_id <> old.variant_id
       or new.outlet_id <> old.outlet_id or new.qty <> old.qty or new.created_at <> old.created_at then
        raise exception 'storefront_stock_holds: nilai tidak boleh diubah';
    end if;
    if old.released_at is not null and new.released_at is distinct from old.released_at then
        raise exception 'storefront_stock_holds: sudah dilepas';
    end if;
    return new;
end $$;
create trigger storefront_stock_holds_guard before update or delete on storefront_stock_holds
    for each row execute function storefront_stock_holds_guard();

alter table storefront_stock_holds enable row level security;
alter table storefront_stock_holds force row level security;
create policy tenant_isolation on storefront_stock_holds
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table storefront_settings add column latitude double precision check (latitude is null or latitude between -90 and 90);
alter table storefront_settings add column longitude double precision check (longitude is null or longitude between -180 and 180);
alter table storefront_settings add constraint storefront_settings_point check ((latitude is null) = (longitude is null));

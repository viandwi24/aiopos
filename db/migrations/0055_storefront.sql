-- PAR-18 Module sales.storefront (Toko online, docs/specs/modules/sales-storefront.md). Expand only.
--
-- storefront_settings   one row per business: the public slug (unique across businesses: it is the URL), the outlet whose
--                       price and stock the shop sells from, switches for opening, payment and delivery methods and the
--                       texts of the shop and of the link page. The bank account for manual transfer is plain text the
--                       owner typed (no account number is validated or stored as a number).
-- storefront_products   the products the owner chose for the online catalog (E-Katalog), with a description and a weight.
-- storefront_orders     one row per online order. Status moves forward only (trigger), money columns never change, rows are
--                       never deleted (ADR-0007). token_hash is the SHA-256 of the tracking token the buyer's browser made;
--                       the token itself is never stored. bill_id is the id the cashier's open bill must carry (chosen by
--                       the server so a QRIS charge is made for exactly that bill, like fnb.qr_order pay-now).
-- storefront_order_lines frozen lines (name, price, quantity as the server priced them). Append-only.
-- storefront_buyers     the buyer's personal data (recipient, phone, address): kept apart from the order, minimal, never
--                       synced to a device, blanked by the retention job (anonymized_at) 90 days after the order ended.
-- storefront_order_events the history of an order (status moves, payment, notes). Append-only.
-- storefront_links      the link page ("halaman tautan"): shop, social and custom links with a click counter (no IP kept).
-- The public lookups read one row each, by slug (app.store_slug) and by tracking token hash (app.store_order_token_hash),
-- the pattern of qr_token_lookup in 0031. Not mirrored in docs/architecture/schema.sql.

create table storefront_settings (
    business_id    uuid        primary key references businesses (id),
    slug           text        not null check (length(slug) between 3 and 40),
    outlet_id      uuid        not null,
    enabled        boolean     not null default false,
    accepting      boolean     not null default true,
    store_name     text        check (store_name is null or length(btrim(store_name)) between 1 and 60),
    tagline        text        check (tagline is null or length(tagline) <= 120),
    description    text        check (description is null or length(description) <= 1000),
    opens_text     text        check (opens_text is null or length(opens_text) <= 200),
    pay_qris       boolean     not null default false,
    pay_transfer   boolean     not null default false,
    pay_cod        boolean     not null default false,
    transfer_info  text        check (transfer_info is null or length(transfer_info) <= 300),
    ship_pickup    boolean     not null default true,
    ship_courier   boolean     not null default false,
    ship_own       boolean     not null default false,
    origin_city    text        check (origin_city is null or length(btrim(origin_city)) between 1 and 60),
    link_title     text        check (link_title is null or length(link_title) <= 60),
    link_bio       text        check (link_bio is null or length(link_bio) <= 200),
    updated_at     timestamptz not null default now(),
    foreign key (business_id, outlet_id) references outlets (business_id, id)
);
create unique index storefront_settings_slug on storefront_settings (slug);

create table storefront_products (
    business_id uuid        not null references businesses (id),
    product_id  uuid        not null,
    description text        check (description is null or length(description) <= 500),
    weight_g    int         not null default 0 check (weight_g between 0 and 100000000),
    sort        int         not null default 0,
    created_at  timestamptz not null default now(),
    primary key (business_id, product_id),
    foreign key (business_id, product_id) references products (business_id, id)
);

create table storefront_orders (
    id             uuid        primary key,
    business_id    uuid        not null references businesses (id),
    outlet_id      uuid        not null,
    code           text        not null check (length(code) between 4 and 12),
    token_hash     text        not null, -- hex SHA-256 of the token (64 characters, checked by the service)
    status         text        not null default 'awaiting_payment'
        check (status in ('awaiting_payment', 'confirmed', 'processing', 'shipped', 'delivered', 'completed', 'cancelled', 'returned')),
    fulfillment    text        not null check (fulfillment in ('pickup', 'courier', 'own_courier')),
    pay_method     text        not null check (pay_method in ('qris', 'transfer', 'cod')),
    payment_status text        not null default 'unpaid' check (payment_status in ('unpaid', 'awaiting', 'paid', 'failed')),
    goods_total    bigint      not null check (goods_total >= 0),
    shipping_fee   bigint      not null default 0 check (shipping_fee >= 0),
    total          bigint      not null check (total >= 0),
    bill_id        uuid        not null,
    intent_id      uuid,
    order_id       uuid,
    proof_note     text        check (proof_note is null or length(proof_note) <= 200),
    note           text        check (note is null or length(note) <= 200),
    created_at     timestamptz not null default now(),
    status_at      timestamptz not null default now(),
    unique (business_id, id),
    unique (business_id, code),
    check (total = goods_total + shipping_fee),
    foreign key (business_id, outlet_id) references outlets (business_id, id)
);
create unique index storefront_orders_token on storefront_orders (token_hash);
create unique index storefront_orders_bill on storefront_orders (business_id, bill_id);
create unique index storefront_orders_intent on storefront_orders (business_id, intent_id) where intent_id is not null;
create index storefront_orders_list on storefront_orders (business_id, created_at desc, id);
create index storefront_orders_status on storefront_orders (business_id, status, created_at desc);

create table storefront_order_lines (
    id           uuid   primary key,
    business_id  uuid   not null references businesses (id),
    order_id     uuid   not null,
    line_no      int    not null default 0,
    variant_id   uuid   not null,
    product_id   uuid   not null,
    product_name text   not null,
    variant_name text   not null default '',
    category_id  uuid,
    qty          int    not null check (qty >= 1),
    unit_price   bigint not null check (unit_price >= 0),
    gross        bigint not null check (gross >= 0),
    tax_exempt   boolean not null default false,
    unique (business_id, id),
    foreign key (business_id, order_id) references storefront_orders (business_id, id),
    foreign key (business_id, variant_id) references product_variants (business_id, id)
);
create index storefront_order_lines_order on storefront_order_lines (business_id, order_id, line_no);

create table storefront_buyers (
    business_id   uuid        not null references businesses (id),
    order_id      uuid        not null,
    recipient     text        not null check (length(btrim(recipient)) between 1 and 80),
    phone         text        check (phone is null or length(phone) between 6 and 20),
    address       text        check (address is null or length(address) <= 300),
    city          text        check (city is null or length(city) <= 60),
    anonymized_at timestamptz,
    created_at    timestamptz not null default now(),
    primary key (business_id, order_id),
    foreign key (business_id, order_id) references storefront_orders (business_id, id)
);

create table storefront_order_events (
    id          uuid        primary key,
    business_id uuid        not null references businesses (id),
    order_id    uuid        not null,
    kind        text        not null check (kind in ('created', 'status', 'payment', 'shipment', 'note')),
    from_status text,
    to_status   text,
    note        text        check (note is null or length(note) <= 200),
    actor_id    uuid,
    created_at  timestamptz not null default now(),
    unique (business_id, id),
    foreign key (business_id, order_id) references storefront_orders (business_id, id),
    foreign key (business_id, actor_id) references memberships (business_id, id)
);
create index storefront_order_events_order on storefront_order_events (business_id, order_id, created_at, id);

create table storefront_links (
    id          uuid        primary key,
    business_id uuid        not null references businesses (id),
    kind        text        not null check (kind in ('store', 'social', 'custom')),
    label       text        not null check (length(btrim(label)) between 1 and 60),
    url         text        not null check (length(url) between 8 and 300),
    enabled     boolean     not null default true,
    sort        int         not null default 0,
    clicks      bigint      not null default 0 check (clicks >= 0),
    archived_at timestamptz,
    created_at  timestamptz not null default now(),
    unique (business_id, id)
);
create index storefront_links_business on storefront_links (business_id, sort);

-- Orders and their lines and history are never deleted; lines and events never change; an order never changes its
-- money, its id or its token, and its status only moves forward (cancelled and returned end it).
create function storefront_orders_guard() returns trigger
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
       or new.bill_id <> old.bill_id or new.created_at <> old.created_at then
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
create trigger storefront_orders_guard before update or delete on storefront_orders
    for each row execute function storefront_orders_guard();
create trigger storefront_order_lines_append_only before update or delete on storefront_order_lines
    for each row execute function forbid_change();
create trigger storefront_order_events_append_only before update or delete on storefront_order_events
    for each row execute function forbid_change();
create trigger storefront_buyers_no_delete before delete on storefront_buyers
    for each row execute function forbid_change();
create trigger storefront_links_no_delete before delete on storefront_links
    for each row execute function forbid_change();

-- RLS: tenant isolation on every table.
alter table storefront_settings enable row level security;
alter table storefront_settings force row level security;
create policy tenant_isolation on storefront_settings
    using (business_id = app_business_id()) with check (business_id = app_business_id());
-- Read only, one row: the shop whose slug the server just received from the public page.
create policy storefront_slug_lookup on storefront_settings for select
    using (slug = nullif(current_setting('app.store_slug', true), ''));

alter table storefront_products enable row level security;
alter table storefront_products force row level security;
create policy tenant_isolation on storefront_products
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table storefront_orders enable row level security;
alter table storefront_orders force row level security;
create policy tenant_isolation on storefront_orders
    using (business_id = app_business_id()) with check (business_id = app_business_id());
-- Read only, one row: the order whose tracking token hash the server just computed.
create policy storefront_order_token_lookup on storefront_orders for select
    using (token_hash = nullif(current_setting('app.store_order_token_hash', true), ''));

alter table storefront_order_lines enable row level security;
alter table storefront_order_lines force row level security;
create policy tenant_isolation on storefront_order_lines
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table storefront_buyers enable row level security;
alter table storefront_buyers force row level security;
create policy tenant_isolation on storefront_buyers
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table storefront_order_events enable row level security;
alter table storefront_order_events force row level security;
create policy tenant_isolation on storefront_order_events
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table storefront_links enable row level security;
alter table storefront_links force row level security;
create policy tenant_isolation on storefront_links
    using (business_id = app_business_id()) with check (business_id = app_business_id());

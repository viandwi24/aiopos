-- Module sales.online_orders (MOD-06 Pesanan online): channels (GoFood, GrabFood, ShopeeFood, ...), a price
-- list per channel, the link of an order to its channel, and orders that arrive from a provider (mock only)
-- and wait for the cashier. Spec: docs/specs/modules/sales-online-orders.md.
-- Orders stay untouched (ADR-0007): the channel of an order is a row here, not a column or ext of orders.
-- The commission is the owner's own estimate (hard rule 8: no partner fee from memory), used by one report.
-- Not mirrored in docs/architecture/schema.sql, like 0003 to 0010.

create table online_channels (
    id                  uuid primary key,
    business_id         uuid        not null references businesses (id),
    name                text        not null check (length(btrim(name)) between 1 and 40),
    commission_bp       int         not null default 0 check (commission_bp between 0 and 10000),
    payment_method_code text,
    provider_code       text        check (provider_code is null or provider_code ~ '^[a-z][a-z0-9_]{1,31}$'),
    provider_store_ref  text        check (provider_store_ref is null or length(provider_store_ref) between 1 and 100),
    inbound_outlet_id   uuid,
    sort                int         not null default 0,
    archived_at         timestamptz,
    created_at          timestamptz not null default now(),
    updated_at          timestamptz not null default now(),
    unique (business_id, id),
    foreign key (business_id, payment_method_code) references payment_methods (business_id, code),
    foreign key (business_id, inbound_outlet_id) references outlets (business_id, id),
    check ((provider_code is null) = (provider_store_ref is null))
);
create unique index online_channels_name on online_channels (business_id, lower(name)) where archived_at is null;
create index online_channels_business on online_channels (business_id, sort);
-- A store reference is only a claim: any business may type any reference, so it is NOT unique. What proves
-- ownership is the connect code the service derives for (channel, store) from a secret only we hold; the webhook
-- must carry it (see onlineorders.HandleWebhook). Several claims on one reference can therefore exist and only the
-- one whose code matches receives the order.
create index online_channels_store on online_channels (provider_code, provider_store_ref)
    where provider_store_ref is not null and archived_at is null;

create table online_channel_prices (
    business_id uuid        not null references businesses (id),
    channel_id  uuid        not null,
    variant_id  uuid        not null,
    price       bigint      not null check (price between 0 and 2000000000),
    updated_at  timestamptz not null default now(),
    primary key (business_id, channel_id, variant_id),
    foreign key (business_id, channel_id) references online_channels (business_id, id),
    foreign key (business_id, variant_id) references product_variants (business_id, id)
);

-- One row per order that belongs to a channel. channel_name and commission_bp are copied when the link is
-- made, so a report of last month does not change when the owner renames a channel or edits the rate.
create table online_order_links (
    id              uuid primary key,
    business_id     uuid        not null references businesses (id),
    order_id        uuid        not null,
    channel_id      uuid        not null,
    channel_name    text        not null,
    commission_bp   int         not null check (commission_bp between 0 and 10000),
    external_ref    text        check (external_ref is null or length(external_ref) between 1 and 100),
    source          text        not null default 'manual' check (source in ('manual', 'inbound')),
    tagged_by       uuid,
    created_at      timestamptz not null default now(),
    updated_at      timestamptz not null default now(),
    unique (business_id, id),
    unique (business_id, order_id),
    foreign key (business_id, order_id) references orders (business_id, id),
    foreign key (business_id, channel_id) references online_channels (business_id, id),
    foreign key (business_id, tagged_by) references memberships (business_id, id)
);
create index online_order_links_channel on online_order_links (business_id, channel_id);

-- Orders that a provider sent and the cashier has not decided on. lines is the provider's list as we read it:
-- [{"name", "sku", "variant_id" (null when unknown), "qty_milli", "unit_price"}]; total is the sum of them.
create table online_inbound_orders (
    id                uuid primary key,
    business_id       uuid        not null references businesses (id),
    outlet_id         uuid        not null,
    channel_id        uuid        not null,
    provider_code     text        not null,
    provider_event_id text        not null check (length(provider_event_id) between 1 and 100),
    external_ref      text        check (external_ref is null or length(external_ref) between 1 and 100),
    customer_name     text        check (customer_name is null or length(customer_name) <= 100),
    note              text        check (note is null or length(note) <= 500),
    lines             jsonb       not null check (jsonb_typeof(lines) = 'array'),
    total             bigint      not null check (total >= 0),
    status            text        not null default 'pending' check (status in ('pending', 'accepted', 'rejected')),
    order_id          uuid,
    decided_by        uuid,
    decided_at        timestamptz,
    received_at       timestamptz not null default now(),
    unique (business_id, id),
    unique (business_id, provider_code, provider_event_id),
    foreign key (business_id, outlet_id) references outlets (business_id, id),
    foreign key (business_id, channel_id) references online_channels (business_id, id),
    foreign key (business_id, decided_by) references memberships (business_id, id),
    check ((status = 'pending') = (decided_at is null))
);
create index online_inbound_outlet on online_inbound_orders (business_id, outlet_id, status);

alter table online_channels enable row level security;
alter table online_channels force row level security;
create policy tenant_isolation on online_channels
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table online_channel_prices enable row level security;
alter table online_channel_prices force row level security;
create policy tenant_isolation on online_channel_prices
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table online_order_links enable row level security;
alter table online_order_links force row level security;
create policy tenant_isolation on online_order_links
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table online_inbound_orders enable row level security;
alter table online_inbound_orders force row level security;
create policy tenant_isolation on online_inbound_orders
    using (business_id = app_business_id()) with check (business_id = app_business_id());

-- A webhook whose signature checked out knows only the provider and the store reference. This function answers
-- (business, channel, outlet) of every active channel that claims that pair (the service then keeps the one whose
-- connect code matches) and nothing else; the pattern of 0025 (scan_business_ids): the
-- policy applies only to the migrating owner, only while online_lookup is on, and the function switches it on
-- for its own duration. pos_app has no other way to read channels of a business that is not its own.
do $$
begin
    execute format(
        'create policy online_channel_lookup on online_channels for select to %I using (current_setting(''app.online_lookup'', true) = ''on'')',
        current_user);
end
$$;

create function online_channel_lookup(p_provider text, p_store_ref text)
    returns table (business_id uuid, channel_id uuid, outlet_id uuid)
    language plpgsql volatile security definer
    set search_path = pg_catalog, public
as $$
declare
    prior text := current_setting('app.online_lookup', true);
begin
    perform set_config('app.online_lookup', 'on', true);
    return query
        select c.business_id, c.id, c.inbound_outlet_id
        from public.online_channels c
        where c.provider_code = p_provider and c.provider_store_ref = p_store_ref
          and c.archived_at is null and c.inbound_outlet_id is not null;
    perform set_config('app.online_lookup', coalesce(prior, ''), true);
end
$$;

revoke all on function online_channel_lookup(text, text) from public;
grant execute on function online_channel_lookup(text, text) to pos_app;

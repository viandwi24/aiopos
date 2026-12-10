-- PAR-18 Module sales.storefront, delivery (docs/specs/modules/sales-storefront.md). Expand only.
--
-- storefront_rates           the owner's own courier table: a fee per destination city (plain configuration, hard rule 8:
--                            no courier rate is written from memory). archived_at retires a row.
-- storefront_shipments       one per shipped order: who carries it (a provider such as the mock courier, or the owner's own
--                            courier), the fee as quoted, the tracking number and the last status. provider_ref is an
--                            unguessable reference the courier's notification carries; with the signature it routes a
--                            notification to its shipment (policy storefront_shipment_lookup, read only).
-- storefront_shipment_events the courier's notifications and the owner's manual moves. Append-only; event_id makes a resend
--                            a no-op (unique per shipment).
-- Not mirrored in docs/architecture/schema.sql.

create table storefront_rates (
    id          uuid        primary key,
    business_id uuid        not null references businesses (id),
    city        text        not null check (length(btrim(city)) between 1 and 60),
    fee         bigint      not null check (fee between 0 and 100000000),
    eta_days    int         check (eta_days is null or eta_days between 0 and 60),
    archived_at timestamptz,
    created_at  timestamptz not null default now(),
    unique (business_id, id)
);
create unique index storefront_rates_city on storefront_rates (business_id, lower(city)) where archived_at is null;

create table storefront_shipments (
    id            uuid        primary key,
    business_id   uuid        not null references businesses (id),
    order_id      uuid        not null,
    kind          text        not null check (kind in ('provider', 'own_courier')),
    provider_code text,
    courier_name  text        not null check (length(courier_name) between 1 and 60),
    service       text        not null default '' check (length(service) <= 60),
    fee           bigint      not null check (fee >= 0),
    sample        boolean     not null default false,
    weight_g      int         not null default 0 check (weight_g >= 0),
    tracking_no   text        check (tracking_no is null or length(tracking_no) between 3 and 60),
    provider_ref  text        check (provider_ref is null or length(provider_ref) between 10 and 80),
    status        text        not null default 'created' check (status in ('created', 'picked_up', 'in_transit', 'delivered', 'failed')),
    created_at    timestamptz not null default now(),
    updated_at    timestamptz not null default now(),
    unique (business_id, id),
    unique (business_id, order_id),
    foreign key (business_id, order_id) references storefront_orders (business_id, id)
);
create unique index storefront_shipments_ref on storefront_shipments (provider_ref) where provider_ref is not null;

create table storefront_shipment_events (
    id          uuid        primary key,
    business_id uuid        not null references businesses (id),
    shipment_id uuid        not null,
    event_id    text        not null check (length(event_id) between 1 and 80),
    status      text        not null check (status in ('created', 'picked_up', 'in_transit', 'delivered', 'failed')),
    note        text        check (note is null or length(note) <= 200),
    occurred_at timestamptz not null default now(),
    created_at  timestamptz not null default now(),
    unique (business_id, id),
    unique (business_id, shipment_id, event_id),
    foreign key (business_id, shipment_id) references storefront_shipments (business_id, id)
);

create trigger storefront_shipments_no_delete before delete on storefront_shipments
    for each row execute function forbid_change();
create trigger storefront_shipment_events_append_only before update or delete on storefront_shipment_events
    for each row execute function forbid_change();
create trigger storefront_rates_no_delete before delete on storefront_rates
    for each row execute function forbid_change();

alter table storefront_rates enable row level security;
alter table storefront_rates force row level security;
create policy tenant_isolation on storefront_rates
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table storefront_shipments enable row level security;
alter table storefront_shipments force row level security;
create policy tenant_isolation on storefront_shipments
    using (business_id = app_business_id()) with check (business_id = app_business_id());
-- Read only, one row: the shipment a signed courier notification names.
create policy storefront_shipment_lookup on storefront_shipments for select
    using (provider_ref = nullif(current_setting('app.shipment_ref', true), ''));

alter table storefront_shipment_events enable row level security;
alter table storefront_shipment_events force row level security;
create policy tenant_isolation on storefront_shipment_events
    using (business_id = app_business_id()) with check (business_id = app_business_id());

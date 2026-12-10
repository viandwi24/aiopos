-- Module retail.price_types (PAR-07 "Tipe pelanggan dan harga"): customer types (Umum, Reseller, Grosir, Member) and a
-- price per type per variant. The module owns these tables (module-system.md section 3.1: prefix, business_id, RLS).
-- It changes no money maths: a typed price is only the unit price that goes into the order, like an outlet price.
-- The customer's type lives in pricetypes_customer_types, not in a new column of customers: the core never reads it,
-- and the module never writes a core table. Orders stay untouched (ADR-0007): what a sale used is a fact in
-- pricetypes_order_tags, written once after the sale.
-- Expand only. Not mirrored in docs/architecture/schema.sql, like 0003 to 0046.

-- A type is never deleted, only archived. Names are unique among the active types, ignoring case.
create table pricetypes_types (
    id              uuid primary key,
    business_id     uuid        not null references businesses (id),
    name            text        not null check (length(btrim(name)) between 1 and 40),
    sort            integer     not null default 0 check (sort between 0 and 1000),
    archived_at     timestamptz,
    created_at      timestamptz not null default now(),
    updated_at      timestamptz not null default now(),
    unique (business_id, id)
);
create unique index pricetypes_types_name on pricetypes_types (business_id, lower(btrim(name))) where archived_at is null;

-- The price of a variant for a type (the base unit; other units are a v1 limit). Clearing a price archives the row
-- so the devices hear about it; setting it again brings the same row back. `id` is what devices key the row by.
create table pricetypes_variant_prices (
    id              uuid primary key,
    business_id     uuid        not null references businesses (id),
    type_id         uuid        not null,
    variant_id      uuid        not null,
    price           bigint      not null check (price >= 0 and price <= 2000000000),
    archived_at     timestamptz,
    updated_at      timestamptz not null default now(),
    unique (business_id, id),
    unique (business_id, type_id, variant_id),
    foreign key (business_id, type_id) references pricetypes_types (business_id, id),
    foreign key (business_id, variant_id) references product_variants (business_id, id)
);
create index pricetypes_prices_variant on pricetypes_variant_prices (business_id, variant_id);

-- The type of a customer; a customer has at most one. type_id null = no type (the row stays so a device hears the
-- removal). Written by the module only.
create table pricetypes_customer_types (
    business_id     uuid        not null references businesses (id),
    customer_id     uuid        not null,
    type_id         uuid,
    updated_at      timestamptz not null default now(),
    primary key (business_id, customer_id),
    foreign key (business_id, customer_id) references customers (business_id, id),
    foreign key (business_id, type_id) references pricetypes_types (business_id, id)
);
create index pricetypes_customer_types_type on pricetypes_customer_types (business_id, type_id) where type_id is not null;

-- What a sale used: the type the cashier priced it with (and its name then), and what the server found when it
-- compared the lines with the type's prices. status: ok, price_unverified (a line differs from the typed price)
-- or no_customer (a type without a customer on the order). Append-only: one row per order (idempotent).
create table pricetypes_order_tags (
    id              uuid primary key,
    business_id     uuid        not null references businesses (id),
    order_id        uuid        not null,
    type_id         uuid        not null,
    type_name       text        not null,
    status          text        not null check (status in ('ok', 'price_unverified', 'no_customer')),
    mismatches      jsonb       not null default '[]',
    created_by      uuid,
    created_at      timestamptz not null default now(),
    unique (business_id, id),
    unique (business_id, order_id),
    foreign key (business_id, order_id) references orders (business_id, id),
    foreign key (business_id, type_id) references pricetypes_types (business_id, id)
);

create trigger pricetypes_order_tags_append_only
    before update or delete on pricetypes_order_tags
    for each row execute function forbid_change();

alter table pricetypes_types enable row level security;
alter table pricetypes_types force row level security;
create policy tenant_isolation on pricetypes_types
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table pricetypes_variant_prices enable row level security;
alter table pricetypes_variant_prices force row level security;
create policy tenant_isolation on pricetypes_variant_prices
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table pricetypes_customer_types enable row level security;
alter table pricetypes_customer_types force row level security;
create policy tenant_isolation on pricetypes_customer_types
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table pricetypes_order_tags enable row level security;
alter table pricetypes_order_tags force row level security;
create policy tenant_isolation on pricetypes_order_tags
    using (business_id = app_business_id()) with check (business_id = app_business_id());

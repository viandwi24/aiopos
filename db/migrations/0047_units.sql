-- Module retail.units (PAR-06 "Satuan dan grosir"): a variant may be sold in more than one unit (pcs, lusin, dus,
-- kg, ons ...) with a conversion factor to its base unit and a price per unit, plus wholesale price tiers by quantity.
-- Stock stays in the base unit. Spec: docs/specs/modules/retail-units.md. The module owns these tables
-- (module-system.md section 3.1: prefix, business_id, RLS). The core never reads them.
-- Orders stay untouched (ADR-0007): the unit of a sold line is a fact in units_order_lines (append-only); the stock
-- the conversion adds is a new ledger row (reason unit_sale / unit_return), never an edit of the core's movement.
-- Expand only. Not mirrored in docs/architecture/schema.sql, like 0003 to 0046.

-- 1. Two new stock ledger reasons. Widening an in-list check, replaced by a superset (the pattern of 0024, 0039).
alter table stock_movements drop constraint if exists stock_movements_reason_check;
alter table stock_movements add constraint stock_movements_reason_check check (reason in
    ('sale', 'refund', 'void', 'adjustment_in', 'adjustment_out', 'opname',
     'purchase', 'transfer_in', 'transfer_out', 'initial', 'opname_late_sync',
     'marketplace_sale', 'marketplace_return', 'unit_sale', 'unit_return')) not valid;
alter table stock_movements validate constraint stock_movements_reason_check;

-- 2. A variant that has unit settings: the name of its base unit ("pcs"). No row = a plain variant.
create table units_variants (
    business_id uuid        not null references businesses (id),
    variant_id  uuid        not null,
    base_unit   text        not null check (length(btrim(base_unit)) between 1 and 20),
    archived_at timestamptz,
    created_at  timestamptz not null default now(),
    updated_at  timestamptz not null default now(),
    primary key (business_id, variant_id),
    foreign key (business_id, variant_id) references product_variants (business_id, id)
);

-- 3. Extra units of a variant. factor is how many base units one of this unit holds (12 for a dus of 12 pcs, 0.1 for an
-- ons when the base is kg). Three decimals, 0.001 to 100000 (keeps quantity x factor inside safe integers).
create table units_variant_units (
    id          uuid        primary key,
    business_id uuid        not null references businesses (id),
    variant_id  uuid        not null,
    name        text        not null check (length(btrim(name)) between 1 and 20),
    factor      numeric(12, 3) not null check (factor between 0.001 and 100000),
    price       bigint      not null check (price between 0 and 2000000000),
    barcode     text        check (barcode is null or length(btrim(barcode)) between 1 and 64),
    sort        integer     not null default 0,
    archived_at timestamptz,
    created_at  timestamptz not null default now(),
    updated_at  timestamptz not null default now(),
    unique (business_id, id),
    foreign key (business_id, variant_id) references units_variants (business_id, variant_id)
);
create unique index units_variant_units_name on units_variant_units (business_id, variant_id, lower(name))
    where archived_at is null;
create unique index units_variant_units_barcode on units_variant_units (business_id, barcode)
    where archived_at is null and barcode is not null;
create index units_variant_units_variant on units_variant_units (business_id, variant_id);

-- 4. Wholesale tiers: from min_qty (in the unit) the price is price. unit_id null = the base unit. A tier is
-- configuration, not a fact: a change replaces the rows of a variant.
create table units_price_tiers (
    id          uuid        primary key,
    business_id uuid        not null references businesses (id),
    variant_id  uuid        not null,
    unit_id     uuid,
    min_qty     numeric(12, 3) not null check (min_qty > 0 and min_qty <= 9999.999),
    price       bigint      not null check (price between 0 and 2000000000),
    unique (business_id, id),
    foreign key (business_id, variant_id) references units_variants (business_id, variant_id),
    foreign key (business_id, unit_id) references units_variant_units (business_id, id)
);
create unique index units_price_tiers_min on units_price_tiers (business_id, variant_id, coalesce(unit_id, '00000000-0000-0000-0000-000000000000'::uuid), min_qty);

-- 5. The unit of a sold line (written by the mutation units.lines right after order.complete). Append-only: a
-- correction would be a refund. expected_price is what the server's own rules gave for that unit and quantity;
-- price_matches says whether the line carried it (false = flagged price_unverified for the owner to review).
create table units_order_lines (
    id             uuid        primary key,
    business_id    uuid        not null references businesses (id),
    order_id       uuid        not null,
    order_line_id  uuid        not null,
    variant_id     uuid        not null,
    unit_id        uuid,
    unit_name      text        not null check (length(btrim(unit_name)) between 1 and 20),
    unit_factor    numeric(12, 3) not null check (unit_factor between 0.001 and 100000),
    expected_price bigint,
    price_matches  boolean     not null default true,
    created_by     uuid,
    created_at     timestamptz not null,
    unique (business_id, id),
    unique (business_id, order_line_id),
    foreign key (business_id, order_id) references orders (business_id, id),
    foreign key (business_id, order_line_id) references order_lines (business_id, id)
);
create index units_order_lines_order on units_order_lines (business_id, order_id);

create trigger units_order_lines_append_only
    before update or delete on units_order_lines
    for each row execute function forbid_change();

alter table units_variants enable row level security;
alter table units_variants force row level security;
create policy tenant_isolation on units_variants
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table units_variant_units enable row level security;
alter table units_variant_units force row level security;
create policy tenant_isolation on units_variant_units
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table units_price_tiers enable row level security;
alter table units_price_tiers force row level security;
create policy tenant_isolation on units_price_tiers
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table units_order_lines enable row level security;
alter table units_order_lines force row level security;
create policy tenant_isolation on units_order_lines
    using (business_id = app_business_id()) with check (business_id = app_business_id());

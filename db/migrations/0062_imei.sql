-- Module retail.imei (PAR-20 "IMEI dan nomor seri"): a variant flagged serialized keeps one row per physical unit,
-- identified by its IMEI or serial number. Spec: docs/specs/modules/retail-imei.md. The module owns these tables
-- (module-system.md section 3.1: prefix, business_id, RLS). The core never reads them and orders stay untouched.
-- A serial is unique per business. A sold serial cannot be sold again until a refund returns it.
-- imei_units holds the current state of a unit (status moves); imei_events and imei_order_lines are facts and are
-- append-only (ADR-0007): a correction is a new row. Expand only. Not mirrored in docs/architecture/schema.sql.

-- 1. Variants that are serialized. No row (or archived) = a plain variant.
create table imei_variants (
    business_id uuid        not null references businesses (id),
    variant_id  uuid        not null,
    kind        text        not null default 'serial' check (kind in ('imei', 'serial')),
    archived_at timestamptz,
    created_at  timestamptz not null default now(),
    updated_at  timestamptz not null default now(),
    primary key (business_id, variant_id),
    foreign key (business_id, variant_id) references product_variants (business_id, id)
);

-- 2. One row per physical unit. serial is stored trimmed and upper-cased. Status: in_stock (received, on the shelf),
-- sold (on a paid order), returned (came back through a refund, sellable again; an owner may also mark it in_stock).
create table imei_units (
    id                 uuid        primary key,
    business_id        uuid        not null references businesses (id),
    variant_id         uuid        not null,
    serial             text        not null check (length(serial) between 1 and 64),
    status             text        not null default 'in_stock' check (status in ('in_stock', 'sold', 'returned')),
    outlet_id          uuid        not null,
    reference          text        check (reference is null or length(btrim(reference)) between 1 and 120),
    sold_order_id      uuid,
    sold_order_line_id uuid,
    sold_at            timestamptz,
    created_by         uuid,
    created_at         timestamptz not null default now(),
    updated_at         timestamptz not null default now(),
    unique (business_id, id),
    unique (business_id, serial),
    foreign key (business_id, variant_id) references imei_variants (business_id, variant_id),
    foreign key (business_id, outlet_id) references outlets (business_id, id),
    foreign key (business_id, sold_order_id) references orders (business_id, id),
    foreign key (business_id, sold_order_line_id) references order_lines (business_id, id),
    check ((status = 'sold') = (sold_order_line_id is not null and sold_order_id is not null))
);
create index imei_units_variant on imei_units (business_id, variant_id, status);
create index imei_units_line on imei_units (business_id, sold_order_line_id) where sold_order_line_id is not null;

-- 3. History of each unit: received, sold, returned, restocked, plus conflict when a sale named a serial that was not
-- available (offline clash). Append-only.
create table imei_events (
    id            uuid        primary key,
    business_id   uuid        not null references businesses (id),
    unit_id       uuid        not null,
    event         text        not null check (event in ('received', 'sold', 'returned', 'restocked', 'conflict')),
    order_id      uuid,
    order_line_id uuid,
    refund_id     uuid,
    outlet_id     uuid,
    note          text        check (note is null or length(note) <= 200),
    actor_id      uuid,
    device_id     uuid,
    created_at    timestamptz not null default now(),
    unique (business_id, id),
    foreign key (business_id, unit_id) references imei_units (business_id, id)
);
create index imei_events_unit on imei_events (business_id, unit_id, created_at);

-- 4. The serials a sale named, as the cashier sent them (written by the mutation retail.imei.lines). ok = false when
-- the serial was not available for that sale (problem names why); the sale itself stays and is flagged for review.
-- Append-only: a correction is a refund.
create table imei_order_lines (
    id            uuid        primary key,
    business_id   uuid        not null references businesses (id),
    order_id      uuid        not null,
    order_line_id uuid        not null,
    variant_id    uuid        not null,
    serial        text        not null check (length(serial) between 1 and 64),
    unit_id       uuid,
    ok            boolean     not null default true,
    problem       text        check (problem is null or problem in ('unknown_serial', 'unavailable', 'wrong_variant')),
    created_by    uuid,
    created_at    timestamptz not null,
    unique (business_id, id),
    unique (business_id, order_line_id, serial),
    foreign key (business_id, order_id) references orders (business_id, id),
    foreign key (business_id, order_line_id) references order_lines (business_id, id),
    foreign key (business_id, unit_id) references imei_units (business_id, id),
    check (ok = (problem is null))
);
create index imei_order_lines_order on imei_order_lines (business_id, order_id);

create trigger imei_events_append_only
    before update or delete on imei_events
    for each row execute function forbid_change();
create trigger imei_order_lines_append_only
    before update or delete on imei_order_lines
    for each row execute function forbid_change();

alter table imei_variants enable row level security;
alter table imei_variants force row level security;
create policy tenant_isolation on imei_variants
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table imei_units enable row level security;
alter table imei_units force row level security;
create policy tenant_isolation on imei_units
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table imei_events enable row level security;
alter table imei_events force row level security;
create policy tenant_isolation on imei_events
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table imei_order_lines enable row level security;
alter table imei_order_lines force row level security;
create policy tenant_isolation on imei_order_lines
    using (business_id = app_business_id()) with check (business_id = app_business_id());

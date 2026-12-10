-- Module retail.bundles (PAR-17 "Paket"): one product sold as a bundle of several variants in fixed quantities,
-- at its own price. The cashier sells it as a normal product (one line, one price); the components leave stock on
-- the server when the sale is paid. Spec: docs/specs/modules/retail-bundles.md. The module owns these tables
-- (module-system.md section 3.1: prefix, business_id, RLS); the core never reads them.
-- Orders and the core's ledger stay untouched (ADR-0007, ADR-0008): what a bundle line was made of is a fact in
-- bundles_order_lines (append-only), and the stock it took is new ledger rows (reason bundle_sale / bundle_return).
-- Expand only. Not mirrored in docs/architecture/schema.sql, like 0003 to 0060.

-- 1. Two new stock ledger reasons. Widening an in-list check, replaced by a superset (the pattern of 0024, 0039, 0047).
alter table stock_movements drop constraint if exists stock_movements_reason_check;
alter table stock_movements add constraint stock_movements_reason_check check (reason in
    ('sale', 'refund', 'void', 'adjustment_in', 'adjustment_out', 'opname',
     'purchase', 'transfer_in', 'transfer_out', 'initial', 'opname_late_sync',
     'marketplace_sale', 'marketplace_return', 'unit_sale', 'unit_return',
     'purchase_return', 'bundle_sale', 'bundle_return')) not valid;
alter table stock_movements validate constraint stock_movements_reason_check;

-- 2. A product that is a bundle. No row = a plain product. Archiving stops the stock deduction for later sales.
create table bundles_products (
    business_id uuid        not null references businesses (id),
    product_id  uuid        not null,
    archived_at timestamptz,
    created_at  timestamptz not null default now(),
    updated_at  timestamptz not null default now(),
    primary key (business_id, product_id),
    foreign key (business_id, product_id) references products (business_id, id)
);

-- 3. What one bundle holds: configuration, replaced as a whole on a change (not a fact; the facts are below).
create table bundles_items (
    business_id          uuid    not null references businesses (id),
    product_id           uuid    not null,
    component_variant_id uuid    not null,
    qty                  integer not null check (qty between 1 and 1000),
    sort                 integer not null default 0,
    primary key (business_id, product_id, component_variant_id),
    foreign key (business_id, product_id) references bundles_products (business_id, product_id),
    foreign key (business_id, component_variant_id) references product_variants (business_id, id)
);
create index bundles_items_component on bundles_items (business_id, component_variant_id);

-- 4. What a sold bundle line was made of, copied when the sale is paid (so a later edit of the bundle changes no
-- sale): one row per component, with the component's cost then (null when the variant had none). The id is the key of
-- the component's stock movement. Append-only: a correction is a refund.
create table bundles_order_lines (
    id                   uuid        primary key,
    business_id          uuid        not null references businesses (id),
    order_id             uuid        not null,
    order_line_id        uuid        not null,
    component_variant_id uuid        not null,
    qty_per              integer     not null check (qty_per between 1 and 1000),
    unit_cost            bigint      check (unit_cost is null or unit_cost >= 0),
    created_at           timestamptz not null default now(),
    unique (business_id, id),
    unique (business_id, order_line_id, component_variant_id),
    foreign key (business_id, order_id) references orders (business_id, id),
    foreign key (business_id, order_line_id) references order_lines (business_id, id),
    foreign key (business_id, component_variant_id) references product_variants (business_id, id)
);
create index bundles_order_lines_order on bundles_order_lines (business_id, order_id);

create trigger bundles_order_lines_append_only
    before update or delete on bundles_order_lines
    for each row execute function forbid_change();

alter table bundles_products enable row level security;
alter table bundles_products force row level security;
create policy tenant_isolation on bundles_products
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table bundles_items enable row level security;
alter table bundles_items force row level security;
create policy tenant_isolation on bundles_items
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table bundles_order_lines enable row level security;
alter table bundles_order_lines force row level security;
create policy tenant_isolation on bundles_order_lines
    using (business_id = app_business_id()) with check (business_id = app_business_id());

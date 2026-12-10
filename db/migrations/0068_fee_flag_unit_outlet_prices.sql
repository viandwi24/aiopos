-- 0068 (PAR-16 + PAR-06): Expand only. Not mirrored in docs/architecture/schema.sql.
--
-- 1. products.fee_flag: the product carries the fee flag ("kena biaya kemasan"). An extra fee whose applies_to is
--    product_flag (business_settings.fees, a jsonb list, no schema change) applies only to lines of flagged products.
--    order_lines.fee_flag copies the flag onto the line when it is sold, like tax_exempt: an order keeps what it was
--    priced with, so a later change of the product never changes a past order, and refunds know which lines carried
--    the fee. Existing rows are false, so every existing order and product is computed exactly as before.
-- 2. units_outlet_prices (module retail.units): the price of an extra unit at one outlet, like variant_outlet_prices
--    does for the variant's own price. No row = the outlet uses the unit's price. Configuration, replaced in place.

alter table products add column fee_flag boolean not null default false;
alter table order_lines add column fee_flag boolean not null default false;

create table units_outlet_prices (
    business_id uuid        not null references businesses (id),
    outlet_id   uuid        not null,
    unit_id     uuid        not null,
    price       bigint      not null check (price between 0 and 2000000000),
    updated_at  timestamptz not null default now(),
    updated_by  uuid,
    primary key (business_id, outlet_id, unit_id),
    foreign key (business_id, outlet_id) references outlets (business_id, id),
    foreign key (business_id, unit_id) references units_variant_units (business_id, id)
);
create index units_outlet_prices_unit on units_outlet_prices (business_id, unit_id);

alter table units_outlet_prices enable row level security;
alter table units_outlet_prices force row level security;
create policy tenant_isolation on units_outlet_prices
    using (business_id = app_business_id()) with check (business_id = app_business_id());

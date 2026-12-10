-- 0034: multi-outlet (PKG-01, docs/specs/tenancy.md, catalog.md, stock.md, reports.md). Expand only.
-- Not mirrored in docs/architecture/schema.sql, like 0003 to 0033.
--
-- Outlets, per-outlet stock (stock_balances, stock_movements.outlet_id) and the outlet scope of staff
-- exist since 0001. What was missing: a price that differs per outlet, and a document that moves stock
-- from one outlet to another. Plan limits (how many outlets) live in billing, not here.

-- 1. Price per outlet: an optional override of product_variants.price. No row = the variant's own price.
--    Removing an override is configuration, not a transaction: orders keep the price they were sold at
--    (order_lines.unit_price). The audit log records every change.
create table variant_outlet_prices (
    business_id uuid        not null references businesses (id),
    outlet_id   uuid        not null,
    variant_id  uuid        not null,
    price       bigint      not null check (price >= 0),
    updated_by  uuid,
    updated_at  timestamptz not null default now(),
    primary key (business_id, outlet_id, variant_id),
    foreign key (business_id, outlet_id) references outlets (business_id, id),
    foreign key (business_id, variant_id) references product_variants (business_id, id),
    foreign key (business_id, updated_by) references memberships (business_id, id)
);
create index variant_outlet_prices_variant on variant_outlet_prices (business_id, variant_id);

-- 2. Stock transfer between two outlets of one business: draft -> sent -> received, or cancelled from
--    draft. Sending writes transfer_out movements at the source, receiving writes transfer_in movements
--    at the destination (possibly in several receipts). The document is the plan and the state; the
--    ledger (stock_movements, append-only) stays the truth of quantities.
--    from <> to, received <= sent and the status rules are enforced by the service (the isolation
--    generator cannot seed cross-column checks).
create table stock_transfers (
    id              uuid primary key,
    business_id     uuid        not null references businesses (id),
    number          text        not null check (length(number) between 1 and 30),
    from_outlet_id  uuid        not null,
    to_outlet_id    uuid        not null,
    status          text        not null default 'draft' check (status in ('draft', 'sent', 'received', 'cancelled')),
    note            text,
    created_by      uuid,
    created_at      timestamptz not null default now(),
    sent_by         uuid,
    sent_at         timestamptz,
    closed_by       uuid,
    closed_at       timestamptz,
    unique (business_id, id),
    unique (business_id, number),
    foreign key (business_id, from_outlet_id) references outlets (business_id, id),
    foreign key (business_id, to_outlet_id) references outlets (business_id, id),
    foreign key (business_id, created_by) references memberships (business_id, id),
    foreign key (business_id, sent_by) references memberships (business_id, id),
    foreign key (business_id, closed_by) references memberships (business_id, id)
);
create index stock_transfers_recent on stock_transfers (business_id, created_at desc, id desc);
create index stock_transfers_from on stock_transfers (business_id, from_outlet_id, status);
create index stock_transfers_to on stock_transfers (business_id, to_outlet_id, status);

create table stock_transfer_lines (
    business_id  uuid          not null references businesses (id),
    transfer_id  uuid          not null,
    variant_id   uuid          not null,
    qty          numeric(14, 3) not null check (qty > 0),
    received_qty numeric(14, 3) not null default 0 check (received_qty >= 0),
    primary key (business_id, transfer_id, variant_id),
    foreign key (business_id, transfer_id) references stock_transfers (business_id, id),
    foreign key (business_id, variant_id) references product_variants (business_id, id)
);

-- One row per receive request; its id is the client's (UUIDv7) so a resent request writes nothing twice.
-- closed_short: the receiver closed the transfer with less than was sent (the difference is lost in transit).
create table stock_transfer_receipts (
    id           uuid primary key,
    business_id  uuid        not null references businesses (id),
    transfer_id  uuid        not null,
    received_by  uuid,
    received_at  timestamptz not null default now(),
    closed_short boolean     not null default false,
    note         text,
    unique (business_id, id),
    foreign key (business_id, transfer_id) references stock_transfers (business_id, id),
    foreign key (business_id, received_by) references memberships (business_id, id)
);
create index stock_transfer_receipts_transfer on stock_transfer_receipts (business_id, transfer_id);

-- A transfer and its receipts are a record: never deleted.
create trigger stock_transfers_no_delete before delete on stock_transfers
    for each row execute function forbid_change();
create trigger stock_transfer_receipts_no_change before update or delete on stock_transfer_receipts
    for each row execute function forbid_change();

alter table variant_outlet_prices enable row level security;
alter table variant_outlet_prices force row level security;
create policy tenant_isolation on variant_outlet_prices
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table stock_transfers enable row level security;
alter table stock_transfers force row level security;
create policy tenant_isolation on stock_transfers
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table stock_transfer_lines enable row level security;
alter table stock_transfer_lines force row level security;
create policy tenant_isolation on stock_transfer_lines
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table stock_transfer_receipts enable row level security;
alter table stock_transfer_receipts force row level security;
create policy tenant_isolation on stock_transfer_receipts
    using (business_id = app_business_id()) with check (business_id = app_business_id());

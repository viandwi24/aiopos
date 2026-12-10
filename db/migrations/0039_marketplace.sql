-- Module sales.marketplace (MOD-11 Marketplace): link catalog variants to marketplace listings, push available
-- stock (on hand minus the owner's safety buffer) and take marketplace orders into the stock ledger.
-- Spec: docs/specs/modules/sales-marketplace.md. The module owns these tables (module-system.md section 3.1).
-- No partner contract exists, so only a mock provider is built; nothing here describes a real marketplace API.
-- The fee percent of a shop is the owner's own estimate (hard rule 8), used by one report only.
-- Stock stays append-only (ADR-0007, ADR-0008): a marketplace order writes new movements (marketplace_sale) and a
-- cancellation writes the opposite ones (marketplace_return); it never edits a movement and creates no POS order.
-- Expand only. Not mirrored in docs/architecture/schema.sql, like 0003 to 0038.

-- 1. Two new ledger reasons. Widening an in-list check, replaced by a superset (the pattern of 0024).
alter table stock_movements drop constraint if exists stock_movements_reason_check;
alter table stock_movements add constraint stock_movements_reason_check check (reason in
    ('sale', 'refund', 'void', 'adjustment_in', 'adjustment_out', 'opname',
     'purchase', 'transfer_in', 'transfer_out', 'initial', 'opname_late_sync',
     'marketplace_sale', 'marketplace_return')) not valid;
alter table stock_movements validate constraint stock_movements_reason_check;

-- 2. A connected shop. outlet_id is the outlet whose stock the shop sells from.
create table marketplace_shops (
    id            uuid primary key,
    business_id   uuid        not null references businesses (id),
    provider_code text        not null check (provider_code ~ '^[a-z][a-z0-9_]{1,31}$'),
    name          text        not null check (length(btrim(name)) between 1 and 60),
    shop_ref      text        not null check (length(shop_ref) between 1 and 100),
    outlet_id     uuid        not null,
    buffer_qty    int         not null default 0 check (buffer_qty between 0 and 1000000),
    fee_bp        int         not null default 0 check (fee_bp between 0 and 10000),
    archived_at   timestamptz,
    created_at    timestamptz not null default now(),
    updated_at    timestamptz not null default now(),
    unique (business_id, id),
    foreign key (business_id, outlet_id) references outlets (business_id, id)
);
-- A shop reference is only a claim any business may type, so it is not unique (the pattern of 0032 after its
-- review): the owner of a shop proves it with the connect code the server derives per (shop, reference).
create index marketplace_shops_ref on marketplace_shops (provider_code, shop_ref) where archived_at is null;
create index marketplace_shops_business on marketplace_shops (business_id, created_at);

-- 3. A listing on a shop, mapped (or not yet) to a catalog variant. The push status is the last known state.
create table marketplace_listings (
    id              uuid primary key,
    business_id     uuid        not null references businesses (id),
    shop_id         uuid        not null,
    listing_ref     text        not null check (length(listing_ref) between 1 and 100),
    title           text        not null check (length(btrim(title)) between 1 and 200),
    sku             text        check (sku is null or length(sku) between 1 and 100),
    variant_id      uuid,
    sync_enabled    boolean     not null default true,
    push_status     text        not null default 'never' check (push_status in ('never', 'ok', 'failed')),
    last_pushed_qty int         check (last_pushed_qty is null or last_pushed_qty >= 0),
    last_push_at    timestamptz,
    last_push_error text        check (last_push_error is null or length(last_push_error) <= 300),
    -- Counts the successful pushes of this listing: the idempotency key of a push is (listing, qty, push_seq + 1),
    -- so a key is never used again once its push went through (stock 5, 4, 5 pushes three different keys).
    push_seq        bigint      not null default 0,
    created_at      timestamptz not null default now(),
    updated_at      timestamptz not null default now(),
    unique (business_id, id),
    unique (business_id, shop_id, listing_ref),
    foreign key (business_id, shop_id) references marketplace_shops (business_id, id),
    foreign key (business_id, variant_id) references product_variants (business_id, id)
);
-- A variant is mapped to at most one listing per shop (the push would otherwise fight itself).
create unique index marketplace_listings_variant on marketplace_listings (business_id, shop_id, variant_id)
    where variant_id is not null;
create index marketplace_listings_variant_lookup on marketplace_listings (business_id, variant_id) where variant_id is not null;

-- 4. The push queue: at most one pending job per listing, so many stock changes become one push (debounce).
-- rev grows with every enqueue and only decides whether a finished push may delete the job. The idempotency key
-- comes from the listing (push_seq), so a retry repeats the key and a later push never does.
create table marketplace_push_jobs (
    id           uuid primary key,
    business_id  uuid        not null references businesses (id),
    listing_id   uuid        not null,
    rev          bigint      not null default 1,
    force        boolean     not null default false,
    first_at     timestamptz not null default now(),
    not_before   timestamptz not null default now(),
    attempts     int         not null default 0,
    locked_until timestamptz,
    dead         boolean     not null default false,
    last_error   text        check (last_error is null or length(last_error) <= 300),
    unique (business_id, id),
    unique (business_id, listing_id),
    foreign key (business_id, listing_id) references marketplace_listings (business_id, id)
);
create index marketplace_push_jobs_due on marketplace_push_jobs (business_id, not_before) where not dead;

-- 5. Every push attempt, append only (the "Riwayat sinkron"). One ok row per idempotency key.
create table marketplace_push_log (
    id              uuid primary key,
    business_id     uuid        not null references businesses (id),
    listing_id      uuid        not null,
    idempotency_key text        not null check (length(idempotency_key) between 1 and 200),
    qty             int         not null check (qty >= 0),
    status          text        not null check (status in ('ok', 'failed', 'skipped')),
    attempt         int         not null default 1,
    error           text        check (error is null or length(error) <= 300),
    created_at      timestamptz not null default now(),
    unique (business_id, id),
    foreign key (business_id, listing_id) references marketplace_listings (business_id, id)
);
create index marketplace_push_log_listing on marketplace_push_log (business_id, listing_id, created_at desc);
create unique index marketplace_push_log_ok on marketplace_push_log (business_id, listing_id, idempotency_key) where status = 'ok';

-- 6. Marketplace orders. Not POS orders: the order of the core is never created or touched (ADR-0007).
-- fee_bp is copied from the shop when the order arrives, so a report of last month does not move.
create table marketplace_orders (
    id            uuid primary key,
    business_id   uuid        not null references businesses (id),
    shop_id       uuid        not null,
    outlet_id     uuid        not null,
    external_ref  text        not null check (length(external_ref) between 1 and 100),
    status        text        not null default 'active' check (status in ('active', 'cancelled')),
    customer_name text        check (customer_name is null or length(customer_name) <= 100),
    note          text        check (note is null or length(note) <= 500),
    total         bigint      not null check (total >= 0),
    fee_bp        int         not null default 0 check (fee_bp between 0 and 10000),
    unmapped_lines int        not null default 0 check (unmapped_lines >= 0),
    ordered_at    timestamptz not null,
    cancelled_at  timestamptz,
    created_at    timestamptz not null default now(),
    unique (business_id, id),
    unique (business_id, shop_id, external_ref),
    foreign key (business_id, shop_id) references marketplace_shops (business_id, id),
    foreign key (business_id, outlet_id) references outlets (business_id, id),
    check ((status = 'cancelled') = (cancelled_at is not null))
);
create index marketplace_orders_shop_day on marketplace_orders (business_id, shop_id, ordered_at desc);

-- The id of a line is the source of its stock movements (stock_movements.ref_line_id), so a resent order or
-- cancellation writes nothing twice. stock_applied: a movement was written for the line (mapped and tracked).
create table marketplace_order_lines (
    id            uuid primary key,
    business_id   uuid        not null references businesses (id),
    order_id      uuid        not null,
    line_no       int         not null check (line_no >= 1),
    listing_id    uuid,
    listing_ref   text        not null check (length(listing_ref) between 1 and 100),
    name          text        not null check (length(name) between 1 and 200),
    sku           text        check (sku is null or length(sku) <= 100),
    variant_id    uuid,
    qty           int         not null check (qty between 1 and 100000),
    unit_price    bigint      not null check (unit_price between 0 and 2000000000),
    stock_applied boolean     not null default false,
    unique (business_id, id),
    unique (business_id, order_id, line_no),
    foreign key (business_id, order_id) references marketplace_orders (business_id, id),
    foreign key (business_id, listing_id) references marketplace_listings (business_id, id),
    foreign key (business_id, variant_id) references product_variants (business_id, id)
);

-- 7. Webhook events already taken, per provider: a replay of the same event id changes nothing.
create table marketplace_webhook_events (
    id            uuid primary key,
    business_id   uuid        not null references businesses (id),
    provider_code text        not null,
    event_id      text        not null check (length(event_id) between 1 and 100),
    event_type    text        not null check (event_type in ('order.created', 'order.cancelled')),
    order_id      uuid,
    received_at   timestamptz not null default now(),
    unique (business_id, id),
    unique (business_id, provider_code, event_id),
    foreign key (business_id, order_id) references marketplace_orders (business_id, id)
);

-- 8. Row level security on every table.
alter table marketplace_shops enable row level security;
alter table marketplace_shops force row level security;
create policy tenant_isolation on marketplace_shops
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table marketplace_listings enable row level security;
alter table marketplace_listings force row level security;
create policy tenant_isolation on marketplace_listings
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table marketplace_push_jobs enable row level security;
alter table marketplace_push_jobs force row level security;
create policy tenant_isolation on marketplace_push_jobs
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table marketplace_push_log enable row level security;
alter table marketplace_push_log force row level security;
create policy tenant_isolation on marketplace_push_log
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table marketplace_orders enable row level security;
alter table marketplace_orders force row level security;
create policy tenant_isolation on marketplace_orders
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table marketplace_order_lines enable row level security;
alter table marketplace_order_lines force row level security;
create policy tenant_isolation on marketplace_order_lines
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table marketplace_webhook_events enable row level security;
alter table marketplace_webhook_events force row level security;
create policy tenant_isolation on marketplace_webhook_events
    using (business_id = app_business_id()) with check (business_id = app_business_id());

-- 9. A webhook whose signature checked out knows only the provider and the shop reference. This function answers
-- every (business, shop) that claims that pair and nothing else (the caller picks the one whose connect code matches); the pattern of 0032 (online_channel_lookup): the policy
-- applies only to the migrating owner, only while app.marketplace_lookup is on, and the function switches it on
-- for its own duration. pos_app has no other way to read shops of a business that is not its own.
do $$
begin
    execute format(
        'create policy marketplace_shop_lookup on marketplace_shops for select to %I using (current_setting(''app.marketplace_lookup'', true) = ''on'')',
        current_user);
end
$$;

create function marketplace_shop_lookup(p_provider text, p_shop_ref text)
    returns table (business_id uuid, shop_id uuid)
    language plpgsql volatile security definer
    set search_path = pg_catalog, public
as $$
declare
    prior text := current_setting('app.marketplace_lookup', true);
begin
    perform set_config('app.marketplace_lookup', 'on', true);
    return query
        select s.business_id, s.id
        from public.marketplace_shops s
        where s.provider_code = p_provider and s.shop_ref = p_shop_ref and s.archived_at is null;
    perform set_config('app.marketplace_lookup', coalesce(prior, ''), true);
end
$$;

revoke all on function marketplace_shop_lookup(text, text) from public;
grant execute on function marketplace_shop_lookup(text, text) to pos_app;

-- 10. The push history is append only, like the ledger it reports on.
create trigger marketplace_push_log_append_only
    before update or delete on marketplace_push_log
    for each row execute function forbid_change();

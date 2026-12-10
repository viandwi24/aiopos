-- Module loyalty.promo (MOD-05 Loyalti dan promo): points, member tiers and scheduled promos.
-- The module owns these tables (module-system.md section 3.1: prefix, business_id, RLS).
-- Orders stay untouched (ADR-0007): points live in an append-only ledger keyed by the order, a promo
-- or point redemption reaches the order only as an ordinary order discount (reason "modul:...").
-- Expand only. Not mirrored in docs/architecture/schema.sql, like 0003 to 0029.

-- One row per business; no row means the defaults (Rp10.000 = 1 poin, 1 poin = Rp100, max 50%).
create table loyalty_settings (
    business_id     uuid primary key references businesses (id),
    earn_amount     bigint      not null default 10000 check (earn_amount between 1 and 1000000000),
    earn_points     integer     not null default 1 check (earn_points between 1 and 1000000),
    redeem_value    bigint      not null default 100 check (redeem_value between 1 and 1000000),
    redeem_min_points integer   not null default 1 check (redeem_min_points between 1 and 1000000),
    redeem_max_bp   integer     not null default 5000 check (redeem_max_bp between 0 and 10000),
    updated_at      timestamptz not null default now()
);

-- Tiers by lifetime points. A tier is never deleted, only archived. earn_multiplier_bp 10000 = x1.
create table loyalty_tiers (
    id                  uuid primary key,
    business_id         uuid        not null references businesses (id),
    name                text        not null check (length(btrim(name)) between 1 and 40),
    min_points          bigint      not null check (min_points >= 0),
    earn_multiplier_bp  integer     not null default 10000 check (earn_multiplier_bp between 10000 and 100000),
    archived_at         timestamptz,
    created_at          timestamptz not null default now(),
    updated_at          timestamptz not null default now(),
    unique (business_id, id)
);
create unique index loyalty_tiers_min on loyalty_tiers (business_id, min_points) where archived_at is null;

-- Scheduled promos. A promo becomes ONE ordinary discount on the cart (percent or amount, on the
-- order or on the matching lines); the maths stays in sales/money.
--   days_mask: bit 0 = Monday ... bit 6 = Sunday; 127 = every day.
--   start_minute / end_minute: minutes after local midnight [start, end); both null = all day.
create table loyalty_promos (
    id              uuid primary key,
    business_id     uuid        not null references businesses (id),
    name            text        not null check (length(btrim(name)) between 1 and 60),
    active          boolean     not null default true,
    starts_on       date,
    ends_on         date,
    days_mask       smallint    not null default 127 check (days_mask between 1 and 127),
    start_minute    smallint    check (start_minute between 0 and 1439),
    end_minute      smallint    check (end_minute between 1 and 1440),
    min_subtotal    bigint      not null default 0 check (min_subtotal >= 0),
    members_only    boolean     not null default false,
    scope           text        not null check (scope in ('order', 'items')),
    category_id     uuid,
    product_id      uuid,
    reward_kind     text        not null check (reward_kind in ('percent', 'amount')),
    reward_value    bigint      not null check (reward_value >= 1),
    archived_at     timestamptz,
    created_at      timestamptz not null default now(),
    updated_at      timestamptz not null default now(),
    unique (business_id, id),
    foreign key (business_id, category_id) references categories (business_id, id),
    foreign key (business_id, product_id) references products (business_id, id),
    check ((start_minute is null) = (end_minute is null)),
    check (start_minute is null or start_minute < end_minute),
    check (starts_on is null or ends_on is null or starts_on <= ends_on),
    check (reward_kind <> 'percent' or reward_value <= 10000),
    check (scope = 'items' or (category_id is null and product_id is null))
);
create index loyalty_promos_business on loyalty_promos (business_id) where archived_at is null;

-- Append-only points ledger. points is signed and never 0. source_key makes a write idempotent:
-- "earn:<order>", "reverse:<refund or order>", "restore:<order>", "redeem:<order>", "adjust:<id>".
-- order_id has no foreign key: a redeem can reach the server before its order does.
create table loyalty_points_ledger (
    id              uuid primary key,
    business_id     uuid        not null references businesses (id),
    customer_id     uuid        not null,
    kind            text        not null check (kind in ('earn', 'redeem', 'reverse_earn', 'restore_redeem', 'adjust')),
    points          integer     not null check (points <> 0),
    order_id        uuid,
    refund_id       uuid,
    base_amount     bigint,
    source_key      text        not null,
    note            text,
    created_by      uuid,
    created_at      timestamptz not null,
    recorded_at     timestamptz not null default now(),
    unique (business_id, id),
    unique (business_id, source_key),
    foreign key (business_id, customer_id) references customers (business_id, id),
    check (kind = 'adjust' or (kind in ('earn', 'restore_redeem') and points > 0)
           or (kind in ('redeem', 'reverse_earn') and points < 0))
);
create index loyalty_ledger_customer on loyalty_points_ledger (business_id, customer_id, created_at desc);
create index loyalty_ledger_order on loyalty_points_ledger (business_id, order_id) where order_id is not null;

create trigger loyalty_points_ledger_append_only
    before update or delete on loyalty_points_ledger
    for each row execute function forbid_change();

-- Running balance, written in the same transaction as the ledger row (like stock_balances).
-- lifetime_points only counts earned points (earn and reverse_earn): it decides the tier.
create table loyalty_balances (
    business_id     uuid        not null references businesses (id),
    customer_id     uuid        not null,
    points          bigint      not null default 0,
    lifetime_points bigint      not null default 0 check (lifetime_points >= 0),
    updated_at      timestamptz not null default now(),
    primary key (business_id, customer_id),
    foreign key (business_id, customer_id) references customers (business_id, id)
);

alter table loyalty_settings enable row level security;
alter table loyalty_settings force row level security;
create policy tenant_isolation on loyalty_settings
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table loyalty_tiers enable row level security;
alter table loyalty_tiers force row level security;
create policy tenant_isolation on loyalty_tiers
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table loyalty_promos enable row level security;
alter table loyalty_promos force row level security;
create policy tenant_isolation on loyalty_promos
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table loyalty_points_ledger enable row level security;
alter table loyalty_points_ledger force row level security;
create policy tenant_isolation on loyalty_points_ledger
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table loyalty_balances enable row level security;
alter table loyalty_balances force row level security;
create policy tenant_isolation on loyalty_balances
    using (business_id = app_business_id()) with check (business_id = app_business_id());

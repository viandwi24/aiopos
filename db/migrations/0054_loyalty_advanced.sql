-- Module loyalty.promo, advanced loyalty (PAR-12): points per product or category, reward items that points can
-- buy, and the active flag of a member. Expand only. Not mirrored in docs/architecture/schema.sql.
--
-- Nothing here changes an old row: a business without point rules earns exactly as before; the ledger stays
-- append-only (imports and resets are ordinary "adjust" rows with a note).

-- Points per item. A product rule beats a category rule. per_unit: `points` for each unit sold (quantity in
-- thousandths on the order line, floored). per_amount: `points` for every `amount` rupiah of the line net.
-- Rules never write money; they decide how many points the earn row of an order holds.
create table loyalty_point_rules (
    id          uuid primary key,
    business_id uuid        not null references businesses (id),
    scope       text        not null check (scope in ('product', 'category')),
    product_id  uuid,
    category_id uuid,
    mode        text        not null check (mode in ('per_unit', 'per_amount')),
    points      integer     not null check (points between 1 and 1000000),
    amount      bigint      check (amount between 1 and 1000000000),
    active      boolean     not null default true,
    archived_at timestamptz,
    created_at  timestamptz not null default now(),
    updated_at  timestamptz not null default now(),
    unique (business_id, id),
    foreign key (business_id, product_id) references products (business_id, id),
    foreign key (business_id, category_id) references categories (business_id, id),
    check ((scope = 'product' and product_id is not null and category_id is null)
        or (scope = 'category' and category_id is not null and product_id is null)),
    check ((mode = 'per_amount') = (amount is not null))
);
create unique index loyalty_point_rules_product on loyalty_point_rules (business_id, product_id)
    where archived_at is null and product_id is not null;
create unique index loyalty_point_rules_category on loyalty_point_rules (business_id, category_id)
    where archived_at is null and category_id is not null;

-- Reward catalogue: a variant that points can buy for free. The sale is an ordinary line with a 100% line discount
-- whose reason is "modul:hadiah:<id>"; the server checks it and takes the points (cost x quantity).
create table loyalty_rewards (
    id          uuid primary key,
    business_id uuid        not null references businesses (id),
    name        text        not null check (length(btrim(name)) between 1 and 60),
    variant_id  uuid        not null,
    points_cost integer     not null check (points_cost between 1 and 1000000),
    active      boolean     not null default true,
    archived_at timestamptz,
    created_at  timestamptz not null default now(),
    updated_at  timestamptz not null default now(),
    unique (business_id, id),
    foreign key (business_id, variant_id) references product_variants (business_id, id)
);
create index loyalty_rewards_business on loyalty_rewards (business_id) where archived_at is null;

-- A member can be switched off: no new points, no redeeming. The balance and the history stay.
alter table loyalty_balances add column active boolean not null default true;

alter table loyalty_point_rules enable row level security;
alter table loyalty_point_rules force row level security;
create policy tenant_isolation on loyalty_point_rules
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table loyalty_rewards enable row level security;
alter table loyalty_rewards force row level security;
create policy tenant_isolation on loyalty_rewards
    using (business_id = app_business_id()) with check (business_id = app_business_id());

-- 0049: module staff.commission (PAR-09, docs/specs/modules/staff-commission.md). Expand only.
-- Not mirrored in docs/architecture/schema.sql, like 0003 onward.
--
-- Commission is a report, not a payment: nothing here touches shifts, cash or the journal. The ledger is
-- written by subscribers of order.paid and refund.created and never changed (ADR-0007): a refund is a
-- new row with a negative amount, on the day of the refund. Groups, rules and members are plain
-- configuration (rules and members may be removed; the ledger keeps the rate it used).

-- A group of staff with a default rate in basis points (10000 = 100%).
create table commission_groups (
    id          uuid primary key,
    business_id uuid        not null references businesses (id),
    name        text        not null check (length(btrim(name)) between 1 and 80),
    rate_bp     integer     not null default 0 check (rate_bp between 0 and 10000),
    archived_at timestamptz,
    created_at  timestamptz not null default now(),
    updated_at  timestamptz not null default now(),
    unique (business_id, id)
);
create unique index commission_groups_name on commission_groups (business_id, lower(name)) where archived_at is null;

-- A rate for everything (scope all), one category or one product of the group. target_id is the
-- category or product id and is null for scope all (the service enforces it: a cross-column check
-- would break the generated isolation fixtures).
create table commission_rules (
    id          uuid primary key,
    business_id uuid        not null references businesses (id),
    group_id    uuid        not null,
    scope       text        not null check (scope in ('all', 'category', 'product')),
    target_id   uuid,
    rate_bp     integer     not null check (rate_bp between 0 and 10000),
    created_at  timestamptz not null default now(),
    unique (business_id, id),
    foreign key (business_id, group_id) references commission_groups (business_id, id)
);
create unique index commission_rules_target on commission_rules (business_id, group_id, scope, target_id) nulls not distinct;

-- Who is in which group, and for which local dates (inclusive; valid_to null = open ended). The service
-- keeps the ranges of one staff member from overlapping.
create table commission_members (
    id            uuid primary key,
    business_id   uuid        not null references businesses (id),
    membership_id uuid        not null,
    group_id      uuid        not null,
    valid_from    date        not null,
    valid_to      date,
    created_at    timestamptz not null default now(),
    unique (business_id, id),
    unique (business_id, membership_id, valid_from),
    foreign key (business_id, membership_id) references memberships (business_id, id),
    foreign key (business_id, group_id) references commission_groups (business_id, id),
    check (valid_to is null or valid_to >= valid_from)
);
create index commission_members_group on commission_members (business_id, group_id);

-- One row per sold line (earned) or refunded line (taken back, negative). source_key makes a
-- redelivered event write nothing twice: "sale:<order_line_id>" and "refund:<refund_line_id>".
-- base_amount is the net value of the line without the tax inside the price; amount =
-- round half up (base_amount x rate_bp / 10000), and its sign follows the base.
create table commission_ledger (
    id             uuid primary key,
    business_id    uuid        not null references businesses (id),
    outlet_id      uuid        not null,
    membership_id  uuid        not null,
    order_id       uuid        not null,
    order_line_id  uuid        not null,
    refund_id      uuid,
    refund_line_id uuid,
    base_amount    bigint      not null,
    rate_bp        integer     not null check (rate_bp between 0 and 10000),
    amount         bigint      not null,
    occurred_at    timestamptz not null,
    source_key     text        not null,
    created_at     timestamptz not null default now(),
    unique (business_id, id),
    unique (business_id, source_key),
    foreign key (business_id, outlet_id) references outlets (business_id, id),
    foreign key (business_id, membership_id) references memberships (business_id, id),
    foreign key (business_id, order_id) references orders (business_id, id),
    foreign key (business_id, order_line_id) references order_lines (business_id, id),
    foreign key (business_id, refund_id) references refunds (business_id, id)
);
create index commission_ledger_report on commission_ledger (business_id, occurred_at, membership_id);
create index commission_ledger_line on commission_ledger (business_id, order_line_id);

create trigger commission_ledger_no_change before update or delete on commission_ledger
    for each row execute function forbid_change();

alter table commission_groups enable row level security;
alter table commission_groups force row level security;
create policy tenant_isolation on commission_groups
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table commission_rules enable row level security;
alter table commission_rules force row level security;
create policy tenant_isolation on commission_rules
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table commission_members enable row level security;
alter table commission_members force row level security;
create policy tenant_isolation on commission_members
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table commission_ledger enable row level security;
alter table commission_ledger force row level security;
create policy tenant_isolation on commission_ledger
    using (business_id = app_business_id()) with check (business_id = app_business_id());

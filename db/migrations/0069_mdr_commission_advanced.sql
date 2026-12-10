-- 0069 (PAR-23 MDR + PAR-09 advanced commission): Expand only. Not mirrored in docs/architecture/schema.sql.
--
-- 1. payment_mdr_rates: the MDR the owner types per payment method (percent in basis points and/or a fixed rupiah
--    per transaction) from an effective date. Empty by default and never filled by the system (AGENTS.md hard
--    rule 8: the rate comes from the owner's bank). Append-only: a change is a new row with a later
--    effective_from, so past days keep the rate they had; a correction on the same day is a newer row (the latest
--    created_at wins). The estimate in the MDR report is computed from these rows, nothing is stored per payment.
-- 2. commission_tiers: monthly targets of a commission group. A tier says "when the staff member's net sales base
--    of the calendar month reaches min_base, a bonus of bonus_rate_bp is paid on that whole base". Configuration
--    (replaced as a whole). The bonus is computed when the month is read, never written to the ledger.
-- 3. commission_line_staff: the staff member who did a line (a stylist for a service), named at the till. One per
--    order line, append-only; without it the closer of the order gets the line, as before.
-- 4. commission_payouts: what the owner paid out for a month of commission. Append-only; a correction is a new
--    row with a negative amount that points at the payout it takes back (reverses_id).

create table payment_mdr_rates (
    id             uuid primary key,
    business_id    uuid        not null references businesses (id),
    method_code    text        not null,
    pct_bp         integer     not null default 0 check (pct_bp between 0 and 10000),
    fixed_amount   bigint      not null default 0 check (fixed_amount between 0 and 1000000000),
    effective_from date        not null,
    note           text        not null default '' check (length(note) <= 200),
    created_by     uuid,
    created_at     timestamptz not null default now(),
    unique (business_id, id),
    foreign key (business_id, method_code) references payment_methods (business_id, code)
);
create index payment_mdr_rates_lookup on payment_mdr_rates (business_id, method_code, effective_from desc, created_at desc);

create trigger payment_mdr_rates_no_change before update or delete on payment_mdr_rates
    for each row execute function forbid_change();

create table commission_tiers (
    id             uuid primary key,
    business_id    uuid        not null references businesses (id),
    group_id       uuid        not null,
    min_base       bigint      not null check (min_base > 0),
    bonus_rate_bp  integer     not null check (bonus_rate_bp between 1 and 10000),
    created_at     timestamptz not null default now(),
    unique (business_id, id),
    unique (business_id, group_id, min_base),
    foreign key (business_id, group_id) references commission_groups (business_id, id)
);

create table commission_line_staff (
    id            uuid primary key,
    business_id   uuid        not null references businesses (id),
    order_id      uuid        not null,
    order_line_id uuid        not null,
    membership_id uuid        not null,
    created_by    uuid,
    created_at    timestamptz not null default now(),
    unique (business_id, id),
    unique (business_id, order_line_id),
    foreign key (business_id, order_id) references orders (business_id, id),
    foreign key (business_id, order_line_id) references order_lines (business_id, id),
    foreign key (business_id, membership_id) references memberships (business_id, id)
);

create trigger commission_line_staff_no_change before update or delete on commission_line_staff
    for each row execute function forbid_change();

create table commission_payouts (
    id            uuid primary key,
    business_id   uuid        not null references businesses (id),
    membership_id uuid        not null,
    period        date        not null, -- first day of the month (the service enforces it)
    amount        bigint      not null check (amount <> 0),
    paid_on       date        not null,
    note          text        not null default '' check (length(note) <= 200),
    reverses_id   uuid,
    created_by    uuid,
    created_at    timestamptz not null default now(),
    unique (business_id, id),
    foreign key (business_id, membership_id) references memberships (business_id, id),
    foreign key (business_id, reverses_id) references commission_payouts (business_id, id)
);
create index commission_payouts_period on commission_payouts (business_id, period, membership_id);

create trigger commission_payouts_no_change before update or delete on commission_payouts
    for each row execute function forbid_change();

alter table payment_mdr_rates enable row level security;
alter table payment_mdr_rates force row level security;
create policy tenant_isolation on payment_mdr_rates
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table commission_tiers enable row level security;
alter table commission_tiers force row level security;
create policy tenant_isolation on commission_tiers
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table commission_line_staff enable row level security;
alter table commission_line_staff force row level security;
create policy tenant_isolation on commission_line_staff
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table commission_payouts enable row level security;
alter table commission_payouts force row level security;
create policy tenant_isolation on commission_payouts
    using (business_id = app_business_id()) with check (business_id = app_business_id());

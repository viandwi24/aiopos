-- Module fnb.tables (MOD-01 Meja): floor areas, tables and which open bills sit on which table.
-- The module owns these three tables (module-system.md section 3.1: prefix, business_id, RLS).
-- Orders stay untouched (ADR-0007): a bill's table is a row here, not a column or ext on orders, so
-- moving a table never rewrites an order. A bill may sit on several tables ("gabung") and a table may
-- hold several bills (split bills); a link is closed with released_at, never deleted.
-- Not mirrored in docs/architecture/schema.sql, like 0003 to 0010.

create table fnb_areas (
    id          uuid primary key,
    business_id uuid        not null references businesses (id),
    outlet_id   uuid        not null,
    name        text        not null check (length(btrim(name)) between 1 and 60),
    sort        int         not null default 0,
    archived_at timestamptz,
    created_at  timestamptz not null default now(),
    unique (business_id, id),
    foreign key (business_id, outlet_id) references outlets (business_id, id)
);
create unique index fnb_areas_name on fnb_areas (business_id, outlet_id, lower(name)) where archived_at is null;
create index fnb_areas_outlet on fnb_areas (business_id, outlet_id, sort);

create table fnb_tables (
    id          uuid primary key,
    business_id uuid        not null references businesses (id),
    outlet_id   uuid        not null,
    area_id     uuid,
    name        text        not null check (length(btrim(name)) between 1 and 40),
    seats       int         check (seats is null or seats between 1 and 99),
    sort        int         not null default 0,
    archived_at timestamptz,
    created_at  timestamptz not null default now(),
    unique (business_id, id),
    foreign key (business_id, outlet_id) references outlets (business_id, id),
    foreign key (business_id, area_id) references fnb_areas (business_id, id)
);
create unique index fnb_tables_name on fnb_tables (business_id, outlet_id, lower(name)) where archived_at is null;
create index fnb_tables_outlet on fnb_tables (business_id, outlet_id, sort);

-- One row per (bill, table) while the bill is on the table. role main = where it was seated,
-- joined = a table pushed to it ("gabung"). released_at is set when the bill is paid, voided, split,
-- moved away or the tables are separated; the row is kept as history.
create table fnb_table_bills (
    id          uuid primary key,
    business_id uuid        not null references businesses (id),
    order_id    uuid        not null,
    table_id    uuid        not null,
    role        text        not null default 'main' check (role in ('main', 'joined')),
    assigned_by uuid,
    assigned_at timestamptz not null default now(),
    released_at timestamptz,
    release_reason text check (release_reason is null or release_reason in ('paid', 'voided', 'split', 'moved', 'separated')),
    unique (business_id, id),
    foreign key (business_id, order_id) references orders (business_id, id),
    foreign key (business_id, table_id) references fnb_tables (business_id, id),
    foreign key (business_id, assigned_by) references memberships (business_id, id)
);
create unique index fnb_table_bills_live on fnb_table_bills (business_id, order_id, table_id) where released_at is null;
create index fnb_table_bills_order on fnb_table_bills (business_id, order_id);
create index fnb_table_bills_table on fnb_table_bills (business_id, table_id) where released_at is null;

alter table fnb_areas enable row level security;
alter table fnb_areas force row level security;
create policy tenant_isolation on fnb_areas
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table fnb_tables enable row level security;
alter table fnb_tables force row level security;
create policy tenant_isolation on fnb_tables
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table fnb_table_bills enable row level security;
alter table fnb_table_bills force row level security;
create policy tenant_isolation on fnb_table_bills
    using (business_id = app_business_id()) with check (business_id = app_business_id());

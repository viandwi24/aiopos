-- PAR-03: simple finance. Income and expenses outside a shift (rent, power, wages, goods bought
-- without a purchase order) by category, for the profit and loss report. Spec: docs/specs/finance.md.
-- A finance entry is a money fact: never updated or deleted (trigger forbid_change). A correction is a
-- new row that points at the one it cancels (voids_entry_id) and copies its kind, category, amount and
-- date, so the pair adds up to zero in the period of the original. Not mirrored in
-- docs/architecture/schema.sql, like 0003 to 0044.

create table finance_categories (
    id          uuid        not null,
    business_id uuid        not null references businesses (id),
    name        text        not null check (length(btrim(name)) between 1 and 60),
    kind        text        not null check (kind in ('income', 'expense')),
    archived_at timestamptz,
    created_at  timestamptz not null default now(),
    primary key (business_id, id),
    unique (business_id, id, kind)
);
-- One name per business whatever the kind or archive state, so the owner never sees two "Sewa".
create unique index finance_categories_name on finance_categories (business_id, lower(btrim(name)));

create table finance_entries (
    id              uuid        not null,
    business_id     uuid        not null references businesses (id),
    -- null: the entry belongs to the whole business, not to one outlet.
    outlet_id       uuid,
    kind            text        not null check (kind in ('income', 'expense')),
    category_id     uuid        not null,
    amount          bigint      not null check (amount > 0),
    -- The local day (business time zone) the money moved, chosen by the person recording.
    occurred_on     date        not null,
    note            text        not null default '' check (length(note) <= 300),
    created_by      uuid,
    -- Set on the reversing row: the entry it cancels. A reversal states its reason in note.
    voids_entry_id  uuid,
    created_at      timestamptz not null default now(),
    primary key (business_id, id),
    -- The category must be of the same kind as the entry.
    foreign key (business_id, category_id, kind) references finance_categories (business_id, id, kind),
    foreign key (business_id, outlet_id) references outlets (business_id, id),
    foreign key (business_id, created_by) references memberships (business_id, id),
    foreign key (business_id, voids_entry_id) references finance_entries (business_id, id),
    check (voids_entry_id is null or length(btrim(note)) > 0)
);
create index finance_entries_day on finance_entries (business_id, occurred_on, id);
create index finance_entries_outlet on finance_entries (business_id, outlet_id, occurred_on);
-- An entry is reversed at most once; two people reversing it at once: one wins, the other gets 409.
create unique index finance_entries_voided_once on finance_entries (business_id, voids_entry_id)
    where voids_entry_id is not null;

alter table finance_categories enable row level security;
alter table finance_categories force row level security;
create policy tenant_isolation on finance_categories
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table finance_entries enable row level security;
alter table finance_entries force row level security;
create policy tenant_isolation on finance_entries
    using (business_id = app_business_id()) with check (business_id = app_business_id());

create trigger finance_entries_append_only
    before update or delete on finance_entries
    for each row execute function forbid_change();
create trigger finance_categories_no_delete
    before delete on finance_categories
    for each row execute function forbid_change();

-- Every business starts with these categories (the trigger runs with the writer's rights, so RLS
-- keeps the rows in the business being created); the existing businesses are backfilled below.
create or replace function default_finance_categories() returns trigger
    language plpgsql
    as $$
    begin
        insert into finance_categories (id, business_id, name, kind) values
            (uuidv7(), new.business_id, 'Sewa', 'expense'),
            (uuidv7(), new.business_id, 'Listrik dan air', 'expense'),
            (uuidv7(), new.business_id, 'Gaji', 'expense'),
            (uuidv7(), new.business_id, 'Bahan dan belanja', 'expense'),
            (uuidv7(), new.business_id, 'Transport', 'expense'),
            (uuidv7(), new.business_id, 'Lain-lain', 'expense'),
            (uuidv7(), new.business_id, 'Pemasukan lain', 'income')
        on conflict do nothing;
        return null;
    end
    $$;

create trigger business_settings_finance_categories
    after insert on business_settings
    for each row execute function default_finance_categories();

alter table finance_categories no force row level security;
alter table business_settings no force row level security;

insert into finance_categories (id, business_id, name, kind)
select uuidv7(), s.business_id, c.name, c.kind
from business_settings s
cross join (values ('Sewa', 'expense'), ('Listrik dan air', 'expense'), ('Gaji', 'expense'),
                   ('Bahan dan belanja', 'expense'), ('Transport', 'expense'), ('Lain-lain', 'expense'),
                   ('Pemasukan lain', 'income')) as c (name, kind)
on conflict do nothing;

alter table finance_categories force row level security;
alter table business_settings force row level security;

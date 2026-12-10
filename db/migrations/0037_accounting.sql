-- Module finance.accounting (MOD-09 Akuntansi): chart of accounts and a double-entry journal that
-- follows sales, refunds, cash and purchases. Spec: docs/specs/modules/finance-accounting.md.
-- Module tables carry the prefix accounting_, business_id and RLS (module-system.md section 3.1).
-- Expand only. Not mirrored in docs/architecture/schema.sql, like 0003 to 0036.
--
-- Money is whole rupiah (bigint). A journal entry and its lines are never updated or deleted
-- (ADR-0007, hard rule 3): a correction is a new entry that reverses the old one.

-- Chart of accounts. Accounts are seeded per business by the module (system_key names the ones the
-- posting rules use); the owner renames them and adds more. An account is archived, never deleted;
-- its type and system_key never change.
create table accounting_accounts (
    id          uuid primary key,
    business_id uuid        not null references businesses (id),
    code        text        not null check (length(btrim(code)) between 1 and 20),
    name        text        not null check (length(btrim(name)) between 1 and 80),
    type        text        not null check (type in ('asset', 'liability', 'equity', 'revenue', 'cogs', 'expense')),
    system_key  text        check (system_key is null or system_key ~ '^[a-z][a-z0-9_]{1,31}$'),
    archived_at timestamptz,
    created_at  timestamptz not null default now(),
    updated_at  timestamptz not null default now(),
    unique (business_id, id),
    unique (business_id, code),
    -- a system account is never archived: the posting rules need it
    check (system_key is null or archived_at is null)
);
create unique index accounting_accounts_system_key on accounting_accounts (business_id, system_key) where system_key is not null;

create function accounting_accounts_guard() returns trigger
    language plpgsql
    as $$
begin
    if tg_op = 'DELETE' then
        raise exception 'akun tidak boleh dihapus, arsipkan saja';
    end if;
    if new.id <> old.id or new.business_id <> old.business_id or new.type <> old.type
       or new.system_key is distinct from old.system_key then
        raise exception 'jenis dan kunci sistem akun tidak boleh diubah';
    end if;
    return new;
end
$$;
create trigger accounting_accounts_guard before update or delete on accounting_accounts
    for each row execute function accounting_accounts_guard();

-- One row per business: when the module started to record. Sales, refunds and cash before this
-- moment are not journaled (the owner enters opening balances as a manual entry).
create table accounting_settings (
    business_id   uuid primary key references businesses (id),
    start_at      timestamptz not null,
    backfilled_at timestamptz,
    created_at    timestamptz not null default now()
);

-- A journal entry. source_type + source_id + kind make it unique, so a redelivered event or a
-- backfill writes nothing twice. A manual entry has source_type 'manual' and its own id as source.
-- entry_date is the day in the business time zone (reports use it); occurred_at is the exact moment.
create table accounting_entries (
    id                uuid primary key,
    business_id       uuid        not null references businesses (id),
    outlet_id         uuid,
    entry_date        date        not null,
    occurred_at       timestamptz not null,
    source_type       text        not null check (source_type in ('order', 'refund', 'payment', 'cash_movement', 'shift_close',
                                  'receivable_payment', 'receivable_writeoff', 'purchase_receipt', 'supplier_payment', 'entry', 'manual')),
    source_id         uuid        not null,
    kind              text        not null default 'post' check (kind in ('post', 'reversal')),
    reverses_entry_id uuid,
    memo              text        not null default '' check (length(memo) <= 200),
    created_by        uuid,
    created_at        timestamptz not null default now(),
    unique (business_id, id),
    unique (business_id, source_type, source_id, kind),
    foreign key (business_id, outlet_id) references outlets (business_id, id),
    foreign key (business_id, reverses_entry_id) references accounting_entries (business_id, id),
    foreign key (business_id, created_by) references memberships (business_id, id),
    check ((kind = 'reversal') = (reverses_entry_id is not null))
);
create index accounting_entries_date on accounting_entries (business_id, entry_date, occurred_at, id);
create index accounting_entries_source on accounting_entries (business_id, source_type, source_id);
-- an entry is reversed at most once
create unique index accounting_entries_reversed_once on accounting_entries (business_id, reverses_entry_id) where reverses_entry_id is not null;

-- Lines. debit and credit are whole rupiah, never negative, and a line is on one side only. The
-- database guarantees what matters for the books: every entry has lines, its debits equal its
-- credits, and lines are only added in the transaction that wrote their entry (triggers below).
create table accounting_lines (
    id          uuid primary key,
    business_id uuid   not null references businesses (id),
    entry_id    uuid   not null,
    line_no     integer not null default 1 check (line_no >= 1),
    account_id  uuid   not null,
    debit       bigint not null default 0 check (debit >= 0),
    credit      bigint not null default 0 check (credit >= 0),
    memo        text   not null default '' check (length(memo) <= 200),
    unique (business_id, id),
    unique (business_id, entry_id, line_no),
    foreign key (business_id, entry_id) references accounting_entries (business_id, id),
    foreign key (business_id, account_id) references accounting_accounts (business_id, id),
    check ((debit = 0) <> (credit = 0)) -- one side per line
);
create index accounting_lines_account on accounting_lines (business_id, account_id);

-- Balance: checked when the transaction commits, after all lines of an entry are in. An entry with
-- no lines, or with debits different from credits, aborts the whole transaction.
create function accounting_check_balanced() returns trigger
    language plpgsql
    as $$
declare
    eid uuid;
    n   bigint;
    d   numeric;
    c   numeric;
begin
    if tg_table_name = 'accounting_entries' then
        eid := new.id;
    else
        eid := new.entry_id;
    end if;
    select count(*), coalesce(sum(debit), 0), coalesce(sum(credit), 0) into n, d, c
    from accounting_lines where business_id = new.business_id and entry_id = eid;
    if n < 1 and tg_table_name = 'accounting_entries' then
        raise exception 'jurnal % harus punya baris', eid using errcode = '23514';
    end if;
    if d <> c then
        raise exception 'jurnal % tidak seimbang: debit % kredit %', eid, d, c using errcode = '23514';
    end if;
    return null;
end
$$;
create constraint trigger accounting_entries_balanced after insert on accounting_entries
    deferrable initially deferred for each row execute function accounting_check_balanced();
create constraint trigger accounting_lines_balanced after insert on accounting_lines
    deferrable initially deferred for each row execute function accounting_check_balanced();

-- Lines are written in the transaction that writes their entry, never added to an older entry.
create function accounting_lines_same_tx() returns trigger
    language plpgsql
    as $$
begin
    if not exists (select 1 from accounting_entries e
                   where e.business_id = new.business_id and e.id = new.entry_id
                     and e.xmin = pg_current_xact_id()::xid) then
        raise exception 'baris jurnal hanya boleh ditambah pada transaksi yang membuat entrinya' using errcode = '42501';
    end if;
    return new;
end
$$;
create trigger accounting_lines_same_tx before insert on accounting_lines
    for each row execute function accounting_lines_same_tx();

create trigger accounting_entries_append_only before update or delete on accounting_entries
    for each row execute function forbid_change();
create trigger accounting_lines_append_only before update or delete on accounting_lines
    for each row execute function forbid_change();

-- Which payments an order entry already holds, so a payment announced after its order was
-- journaled is posted once, and one inside the order entry is not posted again.
create table accounting_payment_marks (
    business_id uuid not null references businesses (id),
    payment_id  uuid not null,
    entry_id    uuid not null,
    primary key (business_id, payment_id),
    foreign key (business_id, entry_id) references accounting_entries (business_id, id)
);

alter table accounting_accounts enable row level security;
alter table accounting_accounts force row level security;
create policy tenant_isolation on accounting_accounts
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table accounting_settings enable row level security;
alter table accounting_settings force row level security;
create policy tenant_isolation on accounting_settings
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table accounting_entries enable row level security;
alter table accounting_entries force row level security;
create policy tenant_isolation on accounting_entries
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table accounting_lines enable row level security;
alter table accounting_lines force row level security;
create policy tenant_isolation on accounting_lines
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table accounting_payment_marks enable row level security;
alter table accounting_payment_marks force row level security;
create policy tenant_isolation on accounting_payment_marks
    using (business_id = app_business_id()) with check (business_id = app_business_id());

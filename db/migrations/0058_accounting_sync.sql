-- 0058 (PAR-21): module finance.accounting, connection to an external accounting provider. Expand only.
-- Spec: docs/specs/modules/finance-accounting.md "Sambungan eksternal". Not mirrored in docs/architecture/schema.sql.
--
-- Only a generic provider interface and a sandbox ("mock") exist; no real provider's API is described here.
--
-- 1. accounting_entries.source_type gains 'purchase_return' (the journal of a return to a supplier, PAR-13 left it
--    unjournaled). Widening an in-list check, replaced by a superset (the pattern of 0024, 0039, 0047).
-- 2. accounting_sync_connections: at most one per business. The provider key is sealed (AES-GCM, a key of its own,
--    ACCOUNTING_SYNC_SECRET) in sealed_key; only key_hint (the last 4 characters) is ever shown.
-- 3. accounting_sync_account_map: our account -> the provider's account code.
-- 4. accounting_sync_pushes: one row per journal entry pushed (unique per entry, so a journal entry reaches the
--    provider once). payload is the document that was handed to the provider; the sandbox keeps nothing else.
--    status moves pending -> sent | failed, and failed -> pending when someone retries; entries themselves
--    stay append-only (ADR-0007), so a push row never touches money, only the state of its delivery.

alter table accounting_entries drop constraint if exists accounting_entries_source_type_check;
alter table accounting_entries add constraint accounting_entries_source_type_check check (source_type in
    ('order', 'refund', 'payment', 'cash_movement', 'shift_close', 'receivable_payment', 'receivable_writeoff',
     'purchase_receipt', 'supplier_payment', 'entry', 'manual', 'purchase_return')) not valid;
alter table accounting_entries validate constraint accounting_entries_source_type_check;

create table accounting_sync_connections (
    business_id    uuid        primary key references businesses (id),
    provider       text        not null check (provider in ('mock')),
    label          text        not null default '' check (length(label) <= 80),
    sealed_key     bytea       not null,
    key_hint       text        not null default '' check (length(key_hint) <= 4),
    -- The sandbox's behaviour, switched from the screen by testers: 'ok' accepts pushes, 'fail' refuses them.
    mock_mode      text        not null default 'ok' check (mock_mode in ('ok', 'fail')),
    -- Entries dated before this day are not pushed (the day the connection was made).
    push_from      date        not null,
    last_test_at   timestamptz,
    last_test_ok   boolean,
    last_test_error text       check (last_test_error is null or length(last_test_error) <= 200),
    created_by     uuid,
    created_at     timestamptz not null default now(),
    updated_at     timestamptz not null default now(),
    foreign key (business_id, created_by) references memberships (business_id, id)
);

create table accounting_sync_account_map (
    business_id   uuid        not null references businesses (id),
    account_id    uuid        not null,
    external_code text        not null check (length(external_code) between 1 and 60),
    updated_at    timestamptz not null default now(),
    primary key (business_id, account_id),
    foreign key (business_id, account_id) references accounting_accounts (business_id, id)
);

create table accounting_sync_pushes (
    id           uuid        primary key,
    business_id  uuid        not null references businesses (id),
    entry_id     uuid        not null,
    status       text        not null default 'pending' check (status in ('pending', 'sent', 'failed')),
    attempts     integer     not null default 0 check (attempts >= 0),
    last_error   text        check (last_error is null or length(last_error) <= 200),
    external_ref text        check (external_ref is null or length(external_ref) <= 100),
    payload      jsonb,
    created_at   timestamptz not null default now(),
    updated_at   timestamptz not null default now(),
    pushed_at    timestamptz,
    unique (business_id, id),
    unique (business_id, entry_id),
    check (status <> 'sent' or (external_ref is not null and pushed_at is not null)),
    foreign key (business_id, entry_id) references accounting_entries (business_id, id)
);
create index accounting_sync_pushes_list on accounting_sync_pushes (business_id, status, created_at desc);

create trigger accounting_sync_pushes_no_delete before delete on accounting_sync_pushes
    for each row execute function forbid_change();

alter table accounting_sync_connections enable row level security;
alter table accounting_sync_connections force row level security;
create policy tenant_isolation on accounting_sync_connections
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table accounting_sync_account_map enable row level security;
alter table accounting_sync_account_map force row level security;
create policy tenant_isolation on accounting_sync_account_map
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table accounting_sync_pushes enable row level security;
alter table accounting_sync_pushes force row level security;
create policy tenant_isolation on accounting_sync_pushes
    using (business_id = app_business_id()) with check (business_id = app_business_id());

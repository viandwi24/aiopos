-- Review of rejected and flagged mutations (US-143, CORE-33, docs/specs/sync.md "Perlu ditinjau").
--
-- The owner sees, per business, every mutation the server answered `rejected` or `needs_review`
-- (sync_receipts) and marks it handled with a note. A rejected mutation wrote nothing, so the server
-- keeps a summary of what the device sent: whitelisted facts only (ids, order number, amounts,
-- counts, reason codes), never the raw payload, so a receipt token or a customer phone number is
-- not copied here. Receipts written before this migration have no summary.
-- Not mirrored in docs/architecture/schema.sql (which stays equal to 0001 + 0002).

alter table sync_receipts add column if not exists summary jsonb
    check (summary is null or jsonb_typeof(summary) = 'object');

-- The admin list: newest first, only the rows that need a look.
create index if not exists sync_receipts_review on sync_receipts (business_id, received_at desc, mutation_id desc)
    where result in ('rejected', 'needs_review');

-- "Sudah ditangani": one row per receipt, written once, never changed (the audit log keeps who and
-- when as well). A held mutation of a revoked device is decided through sync_held_mutations instead.
create table if not exists sync_review_resolutions (
    business_id  uuid not null references businesses (id),
    mutation_id  uuid not null,
    note         text check (note is null or char_length(note) <= 500),
    resolved_by  uuid not null,
    resolved_at  timestamptz not null default now(),
    primary key (business_id, mutation_id),
    foreign key (business_id, mutation_id) references sync_receipts (business_id, mutation_id),
    foreign key (business_id, resolved_by) references memberships (business_id, id)
);

alter table sync_review_resolutions enable row level security;
alter table sync_review_resolutions force row level security;
create policy tenant_isolation on sync_review_resolutions
    using (business_id = app_business_id())
    with check (business_id = app_business_id());

create trigger sync_review_resolutions_append_only
    before update or delete on sync_review_resolutions
    for each row execute function forbid_change();

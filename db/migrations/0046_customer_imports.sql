-- PAR-04: log of customer imports (docs/specs/customers.md). One row per committed import: who, which
-- file (sha256), what came of it. A dry run writes nothing. Rows are never updated or deleted.
create table customer_imports (
    id              uuid primary key,
    business_id     uuid not null references businesses (id),
    file_name       text not null,
    file_sha256     text not null,
    mode            text not null check (mode in ('all_or_nothing', 'valid_only')),
    on_existing     text not null check (on_existing in ('skip', 'update')),
    total_rows      integer not null check (total_rows >= 0),
    created_count   integer not null check (created_count >= 0),
    updated_count   integer not null check (updated_count >= 0),
    skipped_count   integer not null check (skipped_count >= 0),
    error_count     integer not null check (error_count >= 0),
    created_by      uuid,
    created_at      timestamptz not null default now(),
    unique (business_id, id)
);
create index customer_imports_recent on customer_imports (business_id, created_at desc);

alter table customer_imports enable row level security;
alter table customer_imports force row level security;
create policy tenant_isolation on customer_imports
    using (business_id = app_business_id())
    with check (business_id = app_business_id());

create trigger customer_imports_append_only
    before update or delete on customer_imports
    for each row execute function forbid_change();

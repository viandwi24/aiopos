-- 0019: audit log viewer (CORE-35, US-150), data export (CORE-36, US-151) and temporary support
-- access (US-152). Expand only: two new business tables and two indexes on audit_log.

-- 1. The audit viewer pages by id (newest first) and filters by action. Both start with business_id.
create index if not exists audit_log_business_id_desc on audit_log (business_id, id desc);
create index if not exists audit_log_business_action on audit_log (business_id, action, id desc);

-- 2. One row per full data export. The zip is built in the background by the API process and kept
--    here until it expires (docs/specs/platform.md, CORE-36). The row moves pending -> ready | failed;
--    the file is never served after expires_at. Exports are not transactions: the row is updated in
--    place while it is built, and nothing else changes it.
create table data_exports (
    id              uuid not null,
    business_id     uuid not null references businesses (id),
    requested_by    uuid not null,
    requested_by_user uuid,
    status          text not null default 'pending' check (status in ('pending', 'ready', 'failed')),
    file_name       text,
    file_size       bigint check (file_size >= 0),
    file_sha256     text,
    content         bytea,
    row_counts      jsonb not null default '{}',
    error           text,
    created_at      timestamptz not null default now(),
    finished_at     timestamptz,
    expires_at      timestamptz,
    primary key (business_id, id),
    foreign key (business_id, requested_by) references memberships (business_id, id)
);
create index data_exports_recent on data_exports (business_id, created_at desc);

alter table data_exports enable row level security;
alter table data_exports force row level security;
create policy tenant_isolation on data_exports
    using (business_id = app_business_id())
    with check (business_id = app_business_id());

-- 3. Temporary support access (US-152, docs/architecture/multitenancy.md section 4): the owner grants
--    platform support a read-only window. A grant is ended early by setting revoked_at; nothing else
--    changes and rows are never deleted. Whether a grant is active is decided at read time
--    (revoked_at is null and now() between starts_at and expires_at).
create table support_access_grants (
    id              uuid not null,
    business_id     uuid not null references businesses (id),
    granted_by      uuid not null,
    granted_by_user uuid,
    access          text not null default 'read' check (access in ('read')),
    note            text check (note is null or char_length(note) <= 500),
    starts_at       timestamptz not null default now(),
    expires_at      timestamptz not null,
    revoked_at      timestamptz,
    revoked_by      uuid,
    created_at      timestamptz not null default now(),
    primary key (business_id, id),
    foreign key (business_id, granted_by) references memberships (business_id, id),
    foreign key (business_id, revoked_by) references memberships (business_id, id),
    check (expires_at > starts_at),
    check (expires_at <= starts_at + interval '7 days')
);
create index support_access_grants_recent on support_access_grants (business_id, created_at desc);

alter table support_access_grants enable row level security;
alter table support_access_grants force row level security;
create policy tenant_isolation on support_access_grants
    using (business_id = app_business_id())
    with check (business_id = app_business_id());

-- A grant is only ever revoked: no delete, and an update may set revoked_at/revoked_by once.
create or replace function support_access_grants_guard() returns trigger
language plpgsql as $$
begin
    if tg_op = 'DELETE' then
        raise exception 'support_access_grants rows are never deleted' using errcode = 'P0001';
    end if;
    if old.revoked_at is not null
       or new.id <> old.id or new.business_id <> old.business_id or new.granted_by <> old.granted_by
       or new.granted_by_user is distinct from old.granted_by_user or new.access <> old.access
       or new.note is distinct from old.note or new.starts_at <> old.starts_at
       or new.expires_at <> old.expires_at or new.created_at <> old.created_at
       or new.revoked_at is null then
        raise exception 'a support access grant can only be revoked, once' using errcode = 'P0001';
    end if;
    return new;
end;
$$;

create trigger support_access_grants_guard
    before update or delete on support_access_grants
    for each row execute function support_access_grants_guard();

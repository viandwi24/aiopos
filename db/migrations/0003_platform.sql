-- Platform tables and the runtime role.
-- Role pos_app is what the API runs as. It does not own any table, has no BYPASSRLS and is not a
-- superuser, so FORCE ROW LEVEL SECURITY applies to it (docs/architecture/multitenancy.md).
-- The migrating (owner) role stays the owner; the API pool does SET ROLE pos_app on every
-- connection (internal/platform/db).
--
-- Roles belong to the cluster, not to one database, so the advisory lock of the migration runner
-- (per database) does not order two databases migrating at the same moment (parallel test
-- packages, a fresh CI service container). Both blocks therefore tolerate losing that race.

do $$
begin
    if not exists (select 1 from pg_roles where rolname = 'pos_app') then
        create role pos_app nologin nosuperuser nocreatedb nocreaterole noinherit nobypassrls;
    end if;
exception
    -- Another session created it between the check and the create: it is what we wanted.
    when duplicate_object or unique_violation then null;
end
$$;

-- The owner must be a member to SET ROLE. A superuser is a member of everything already.
do $$
begin
    if not (select rolsuper from pg_roles where rolname = current_user) then
        execute format('grant pos_app to %I', current_user);
    end if;
exception
    -- Same race on the membership row ("tuple concurrently updated" is internal_error).
    when duplicate_object or unique_violation or internal_error then null;
end
$$;

-- Result of a POST per Idempotency-Key, kept 24 h (docs/architecture/api-conventions.md section 4).
-- Platform table, not a tenant table: scope is a hash of the caller identity (session or device
-- token plus business), so one caller cannot read another's rows. Only httpx's store touches it.
-- The isolation test lists it as a non-tenant table on purpose.
create table idempotency_keys (
    scope           text not null,
    key             uuid not null,
    request_hash    bytea not null,
    locked_at       timestamptz not null default now(),
    created_at      timestamptz not null default now(),
    completed_at    timestamptz,
    status          integer,
    response_headers jsonb,
    response_body   bytea,
    primary key (scope, key),
    constraint idempotency_done_has_status check ((completed_at is null) = (status is null))
);
create index idempotency_keys_created on idempotency_keys (created_at);

grant usage on schema public to pos_app;
grant select, insert, update, delete on all tables in schema public to pos_app;
grant usage, select on all sequences in schema public to pos_app;
-- Tables and sequences created by later migrations get the same grants.
alter default privileges in schema public grant select, insert, update, delete on tables to pos_app;
alter default privileges in schema public grant usage, select on sequences to pos_app;

-- The blanket grant above also covered the migration ledger. The API may read which migrations
-- ran (for /readyz) but never change them.
revoke insert, update, delete, truncate on schema_migrations from pos_app;

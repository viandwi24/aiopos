-- 0042: public API and outgoing webhooks for third parties (Tahap 3, docs/specs/public-api.md).
-- Expand only. Not mirrored in docs/architecture/schema.sql, like 0003 onwards.
--
--   api_keys                   one row per key; only the SHA-256 hash and a 12 character prefix are kept.
--   webhook_endpoints          the owner's URLs with the event types they want; the signing secret is stored
--                              encrypted (the server must be able to sign), never in clear text.
--   webhook_deliveries         one row per (endpoint, event): the outbox of webhooks, with retry state.
--   webhook_delivery_attempts  append-only log of each HTTP attempt (status code and error code, no body).
--
-- The public API and the delivery job both start without a business. They learn it through two read-only
-- security definer functions (pattern of 0025 and 0038); all work then runs in tenant.Tx.

create table api_keys (
    id                 uuid primary key,
    business_id        uuid        not null references businesses (id),
    name               text        not null check (length(btrim(name)) between 1 and 80),
    prefix             text        not null check (length(prefix) between 8 and 16),
    key_hash           text        not null unique,
    scopes             text[]      not null,
    rate_limit_per_min integer     not null default 120 check (rate_limit_per_min between 10 and 1200),
    created_by         uuid,
    created_at         timestamptz not null default now(),
    last_used_at       timestamptz,
    revoked_at         timestamptz,
    revoked_by         uuid,
    unique (business_id, id),
    foreign key (business_id, created_by) references memberships (business_id, id),
    foreign key (business_id, revoked_by) references memberships (business_id, id)
);
create index api_keys_business on api_keys (business_id, created_at desc);

-- A key is never deleted and its facts never change: only last_used_at moves, and revoked_at leaves null once.
create function api_keys_guard() returns trigger
    language plpgsql
    as $$
begin
    if tg_op = 'DELETE' then
        raise exception 'api_keys tidak boleh dihapus';
    end if;
    if new.id is distinct from old.id or new.business_id is distinct from old.business_id
        or new.name is distinct from old.name or new.prefix is distinct from old.prefix
        or new.key_hash is distinct from old.key_hash or new.scopes is distinct from old.scopes
        or new.rate_limit_per_min is distinct from old.rate_limit_per_min
        or new.created_by is distinct from old.created_by or new.created_at is distinct from old.created_at then
        raise exception 'api_keys: hanya last_used_at dan pencabutan yang boleh berubah';
    end if;
    if old.revoked_at is not null and (new.revoked_at is distinct from old.revoked_at
        or new.revoked_by is distinct from old.revoked_by) then
        raise exception 'api_keys: kunci yang sudah dicabut tidak bisa diubah lagi';
    end if;
    return new;
end
$$;
create trigger api_keys_guard before update or delete on api_keys
    for each row execute function api_keys_guard();

create table webhook_endpoints (
    id                   uuid primary key,
    business_id          uuid        not null references businesses (id),
    url                  text        not null check (length(url) between 10 and 500),
    description          text        not null default '' check (length(description) <= 200),
    event_types          text[]      not null,
    secret_enc           bytea       not null,
    secret_hint          text        not null check (length(secret_hint) between 1 and 8),
    status               text        not null default 'active' check (status in ('active', 'disabled')),
    disabled_reason      text        check (disabled_reason in ('manual', 'auto_failures')),
    consecutive_failures integer     not null default 0 check (consecutive_failures >= 0),
    created_by           uuid,
    created_at           timestamptz not null default now(),
    updated_at           timestamptz not null default now(),
    disabled_at          timestamptz,
    unique (business_id, id),
    foreign key (business_id, created_by) references memberships (business_id, id)
);
create index webhook_endpoints_business on webhook_endpoints (business_id, created_at);

-- Endpoints are switched off, never removed: their delivery log stays readable.
create trigger webhook_endpoints_no_delete before delete on webhook_endpoints
    for each row execute function forbid_change();

create table webhook_deliveries (
    id              uuid primary key,
    business_id     uuid        not null references businesses (id),
    endpoint_id     uuid        not null,
    event_id        uuid        not null,
    event_type      text        not null check (length(event_type) between 3 and 60),
    payload         jsonb       not null check (jsonb_typeof(payload) = 'object'),
    status          text        not null default 'pending' check (status in ('pending', 'delivered', 'failed', 'dead')),
    attempts        integer     not null default 0 check (attempts >= 0),
    next_attempt_at timestamptz not null default now(),
    leased_until    timestamptz, -- set while a worker has the delivery out; a resend waits for it
    last_status_code integer,
    last_error      text        check (length(last_error) <= 60),
    delivered_at    timestamptz,
    created_at      timestamptz not null default now(),
    updated_at      timestamptz not null default now(),
    unique (business_id, id),
    unique (endpoint_id, event_id),
    foreign key (business_id, endpoint_id) references webhook_endpoints (business_id, id)
);
create index webhook_deliveries_due on webhook_deliveries (business_id, next_attempt_at)
    where status in ('pending', 'failed');
create index webhook_deliveries_endpoint on webhook_deliveries (business_id, endpoint_id, created_at desc);
create trigger webhook_deliveries_no_delete before delete on webhook_deliveries
    for each row execute function forbid_change();

create table webhook_delivery_attempts (
    id          uuid primary key,
    business_id uuid        not null references businesses (id),
    delivery_id uuid        not null,
    attempt_no  integer     not null check (attempt_no >= 1),
    started_at  timestamptz not null default now(),
    duration_ms integer     not null default 0 check (duration_ms >= 0),
    status_code integer,
    error_code  text        check (length(error_code) <= 60),
    unique (business_id, id),
    foreign key (business_id, delivery_id) references webhook_deliveries (business_id, id)
);
create index webhook_delivery_attempts_delivery on webhook_delivery_attempts (business_id, delivery_id, started_at desc);
create trigger webhook_delivery_attempts_append_only before update or delete on webhook_delivery_attempts
    for each row execute function forbid_change();

alter table api_keys enable row level security;
alter table api_keys force row level security;
create policy tenant_isolation on api_keys
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table webhook_endpoints enable row level security;
alter table webhook_endpoints force row level security;
create policy tenant_isolation on webhook_endpoints
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table webhook_deliveries enable row level security;
alter table webhook_deliveries force row level security;
create policy tenant_isolation on webhook_deliveries
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table webhook_delivery_attempts enable row level security;
alter table webhook_delivery_attempts force row level security;
create policy tenant_isolation on webhook_delivery_attempts
    using (business_id = app_business_id()) with check (business_id = app_business_id());

-- A request with an API key knows only the hash of the key. This function answers (business, key, scopes, limit,
-- revocation) for that hash and nothing else. The policy applies only to the migrating owner, only while
-- app.api_key_lookup is on, and the function switches it on for its own duration (the pattern of 0025).
do $$
begin
    execute format(
        'create policy api_key_lookup on api_keys for select to %I using (current_setting(''app.api_key_lookup'', true) = ''on'')',
        current_user);
end
$$;

create function api_key_lookup(p_hash text)
    returns table (id uuid, business_id uuid, scopes text[], rate_limit_per_min integer, revoked_at timestamptz, last_used_at timestamptz)
    language plpgsql volatile security definer
    set search_path = pg_catalog, public
as $$
declare
    prior text := current_setting('app.api_key_lookup', true);
begin
    perform set_config('app.api_key_lookup', 'on', true);
    return query
        select k.id, k.business_id, k.scopes, k.rate_limit_per_min, k.revoked_at, k.last_used_at
        from public.api_keys k where k.key_hash = p_hash;
    perform set_config('app.api_key_lookup', coalesce(prior, ''), true);
end
$$;

revoke all on function api_key_lookup(text) from public;
grant execute on function api_key_lookup(text) to pos_app;

-- The delivery job learns which businesses have a webhook due, and nothing about the rows themselves.
do $$
begin
    execute format(
        'create policy webhook_due_scan on webhook_deliveries for select to %I using (current_setting(''app.webhook_scan'', true) = ''on'')',
        current_user);
end
$$;

create function scan_webhook_due_businesses(p_now timestamptz, p_limit integer) returns setof uuid
    language plpgsql volatile security definer
    set search_path = pg_catalog, public
as $$
declare
    prior text := current_setting('app.webhook_scan', true);
begin
    perform set_config('app.webhook_scan', 'on', true);
    return query
        select d.business_id from public.webhook_deliveries d
        where d.status in ('pending', 'failed') and d.next_attempt_at <= p_now
          and (d.leased_until is null or d.leased_until <= p_now)
        group by d.business_id
        order by min(d.next_attempt_at)
        limit p_limit;
    perform set_config('app.webhook_scan', coalesce(prior, ''), true);
end
$$;

revoke all on function scan_webhook_due_businesses(timestamptz, integer) from public;
grant execute on function scan_webhook_due_businesses(timestamptz, integer) to pos_app;

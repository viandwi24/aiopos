-- Authentication: sessions, one-time codes, attempt counters and the lookup policies auth needs
-- before a business is known (docs/architecture/auth-and-roles.md, multitenancy.md section 3).
-- All new tables are global (no business_id): they are touched by internal/platform/auth only.

alter table users add column email_verified_at timestamptz;

-- Admin web sessions. The cookie holds a random 256-bit token; only its SHA-256 is stored.
create table sessions (
    id              uuid primary key,
    user_id         uuid not null references users (id),
    token_hash      bytea not null unique,
    created_at      timestamptz not null default now(),
    last_seen_at    timestamptz not null default now(),
    expires_at      timestamptz not null,           -- absolute limit, 30 days
    reauth_at       timestamptz not null default now(), -- last password entry, for sensitive actions
    revoked_at      timestamptz,
    user_agent      text
);
create index sessions_user_active on sessions (user_id) where revoked_at is null;

-- One-time codes for verifying a phone or email and for password recovery. The code is stored as
-- an HMAC, never in clear; five wrong tries burn the challenge.
create table otp_challenges (
    id              uuid primary key,
    purpose         text not null check (purpose in ('verify_contact', 'reset_password')),
    contact_kind    text not null check (contact_kind in ('phone', 'email')),
    contact         text not null,
    user_id         uuid not null references users (id),
    code_hash       bytea not null,
    created_at      timestamptz not null default now(),
    expires_at      timestamptz not null,
    attempts        smallint not null default 0,
    consumed_at     timestamptz
);
create index otp_challenges_open on otp_challenges (contact, purpose) where consumed_at is null;

-- Events counted by the rate limiter. subject is a hash of the account or address, never the value.
create table auth_attempts (
    id              bigserial primary key,
    bucket          text not null,
    subject         text not null,
    at              timestamptz not null default now()
);
create index auth_attempts_lookup on auth_attempts (bucket, subject, at);

-- Lookups before the business is known. Each one exposes only the rows that belong to the caller's
-- own proof (a user id the server just authenticated, or the hash of a device token) and only for
-- reading, so no SECURITY DEFINER function (and no dependence on who owns the tables) is needed.
-- RLS stays on: without these settings the tables still show nothing.
create or replace function app_user_id() returns uuid
    language sql stable
    as $$ select nullif(current_setting('app.user_id', true), '')::uuid $$;

create policy device_token_lookup on devices for select
    using (token_hash = nullif(current_setting('app.device_token_hash', true), ''));

create policy member_self_lookup on memberships for select
    using (user_id = app_user_id());

create policy business_member_lookup on businesses for select
    using (exists (
        select 1 from memberships m
        where m.business_id = businesses.id and m.user_id = app_user_id()));

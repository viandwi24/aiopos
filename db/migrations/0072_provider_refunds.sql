-- CORE-38 (ADR-0023, docs/architecture/payments.md section 5): a refund of money that was paid by a provider-backed
-- QRIS charge is also asked of the provider (Piti refunds are processed by Piti and may stay pending).
--
-- The refund itself stays what it was: refunds / refund_payments are append-only (ADR-0007) and the cashier's
-- refund is never blocked by the provider. This table is the server's own work queue and ledger of the provider
-- side: one row per (refund, charge), created by the core subscription of refund.created, worked by a job. Its
-- id doubles as the provider's Idempotency-Key (a new attempt after a definite failure is a new row with a new id; the old
-- row ends as 'retried'), so a retry or a replay never refunds twice. The row's status moves
-- (queued, pending, succeeded, failed, needs_attention): it is provider state, not a money record, so it is not
-- append-only; the money record is refund_payments.
create table payment_provider_refunds (
    id                 uuid primary key,   -- uuid v5 of (refund id, intent id, attempt): the same on every replay
    business_id        uuid not null references businesses (id),
    refund_id          uuid not null,
    intent_id          uuid not null,
    provider_code      text not null,
    provider_ref       text not null,      -- the charge at the provider (pay_...)
    amount             bigint not null check (amount > 0),
    attempt            integer not null default 1 check (attempt >= 1), -- a new ask after a definite failure is a new row
    status             text not null default 'queued'
                       check (status in ('queued', 'pending', 'succeeded', 'failed', 'needs_attention', 'retried')),
    definite           boolean not null default false, -- the provider gave a definite answer (rejected or failed): a new ask needs a new key
    provider_refund_ref text,              -- the provider's refund id (rf_...), once it answered
    attempts           integer not null default 0,
    next_attempt_at    timestamptz not null default now(),
    leased_until       timestamptz,
    last_error         text check (last_error is null or char_length(last_error) <= 300),
    created_at         timestamptz not null default now(),
    updated_at         timestamptz not null default now(),
    unique (business_id, id),
    unique (business_id, refund_id, intent_id, attempt),
    foreign key (business_id, refund_id) references refunds (business_id, id),
    foreign key (business_id, intent_id) references payment_intents (business_id, id)
);
create index payment_provider_refunds_due on payment_provider_refunds (next_attempt_at)
    where status in ('queued', 'pending');

alter table payment_provider_refunds enable row level security;
alter table payment_provider_refunds force row level security;
create policy tenant_isolation on payment_provider_refunds
    using (business_id = app_business_id()) with check (business_id = app_business_id());

-- The job learns which businesses have a provider refund due, and nothing about the rows (same shape as 0042).
do $$
begin
    execute format(
        'create policy provider_refund_due_scan on payment_provider_refunds for select to %I using (current_setting(''app.provider_refund_scan'', true) = ''on'')',
        current_user);
end
$$;

create function scan_provider_refund_due_businesses(p_now timestamptz, p_limit integer) returns setof uuid
    language plpgsql volatile security definer
    set search_path = pg_catalog, public
as $$
declare
    prior text := current_setting('app.provider_refund_scan', true);
begin
    perform set_config('app.provider_refund_scan', 'on', true);
    return query
        select r.business_id from public.payment_provider_refunds r
        where r.status in ('queued', 'pending') and r.next_attempt_at <= p_now
          and (r.leased_until is null or r.leased_until <= p_now)
        group by r.business_id
        order by min(r.next_attempt_at)
        limit p_limit;
    perform set_config('app.provider_refund_scan', coalesce(prior, ''), true);
end
$$;

revoke all on function scan_provider_refund_due_businesses(timestamptz, integer) from public;
grant execute on function scan_provider_refund_due_businesses(timestamptz, integer) to pos_app;

-- ---------------------------------------------------------------------------------------------------------------------
-- Background scans that visit every business (CORE-38 review). Same shape as the refund scan above: a select-only policy
-- that is true only while a SECURITY DEFINER function runs, so pos_app can learn business ids and nothing else.
-- ---------------------------------------------------------------------------------------------------------------------

-- Who registered a sub-merchant, for the per-user limit (the registration itself is the account row).
alter table payment_provider_accounts add column registered_by_user uuid;

do $$
begin
    execute format(
        'create policy piti_account_scan on payment_provider_accounts for select to %I using (current_setting(''app.piti_account_scan'', true) = ''on'')',
        current_user);
    execute format(
        'create policy pending_intent_scan on payment_intents for select to %I using (current_setting(''app.pending_intent_scan'', true) = ''on'')',
        current_user);
end
$$;

-- Platform sub-merchants whose state can still change at Piti (not yet live and signed, or never synced) and that
-- were not read since p_before: the periodic refresh job (merchant.* events are handled too, this is the safety net).
create function scan_piti_accounts_due(p_before timestamptz, p_limit integer) returns table (business_id uuid)
    language plpgsql volatile security definer
    set search_path = pg_catalog, public
as $$
declare
    prior text := current_setting('app.piti_account_scan', true);
begin
    perform set_config('app.piti_account_scan', 'on', true);
    return query
        select a.business_id from public.payment_provider_accounts a
        where a.provider_code = 'piti' and a.merchant_ref is not null
          and (a.merchant_status is distinct from 'live' or a.verification_status is distinct from 'approved'
               or a.agreement_status is distinct from 'signed')
          and (a.last_synced_at is null or a.last_synced_at < p_before)
        order by a.last_synced_at nulls first
        limit p_limit;
    perform set_config('app.piti_account_scan', coalesce(prior, ''), true);
end
$$;

-- The business of a sub-merchant id named by a signed merchant.* notification (the sender is proven by the signature;
-- the business still comes from our own row, never from the body).
create function piti_merchant_business(p_ref text) returns uuid
    language plpgsql volatile security definer
    set search_path = pg_catalog, public
as $$
declare
    prior text := current_setting('app.piti_account_scan', true);
    found uuid;
begin
    perform set_config('app.piti_account_scan', 'on', true);
    select a.business_id into found from public.payment_provider_accounts a
        where a.provider_code = 'piti' and a.merchant_ref = p_ref;
    perform set_config('app.piti_account_scan', coalesce(prior, ''), true);
    return found;
end
$$;

-- How many sub-merchants a user account has registered (all businesses), for the per-user limit.
create function count_piti_registrations(p_user uuid) returns integer
    language plpgsql volatile security definer
    set search_path = pg_catalog, public
as $$
declare
    prior text := current_setting('app.piti_account_scan', true);
    n integer;
begin
    perform set_config('app.piti_account_scan', 'on', true);
    select count(*) into n from public.payment_provider_accounts a
        where a.provider_code = 'piti' and a.registered_by_user = p_user;
    perform set_config('app.piti_account_scan', coalesce(prior, ''), true);
    return n;
end
$$;

-- Businesses with a Piti QRIS charge still pending after p_before that no webhook has settled: the status job asks Piti.
create function scan_pending_intent_businesses(p_before timestamptz, p_limit integer) returns table (business_id uuid)
    language plpgsql volatile security definer
    set search_path = pg_catalog, public
as $$
declare
    prior text := current_setting('app.pending_intent_scan', true);
begin
    perform set_config('app.pending_intent_scan', 'on', true);
    return query
        select i.business_id from public.payment_intents i
        where i.status = 'pending' and i.provider_ref is not null and i.provider_code in ('piti', 'piti_own')
          and i.created_at < p_before and i.expires_at > now()
        group by i.business_id
        order by min(i.created_at)
        limit p_limit;
    perform set_config('app.pending_intent_scan', coalesce(prior, ''), true);
end
$$;

revoke all on function scan_piti_accounts_due(timestamptz, integer) from public;
revoke all on function piti_merchant_business(text) from public;
revoke all on function count_piti_registrations(uuid) from public;
revoke all on function scan_pending_intent_businesses(timestamptz, integer) from public;
grant execute on function scan_piti_accounts_due(timestamptz, integer) to pos_app;
grant execute on function piti_merchant_business(text) to pos_app;
grant execute on function count_piti_registrations(uuid) to pos_app;
grant execute on function scan_pending_intent_businesses(timestamptz, integer) to pos_app;

-- The QR of a charge lives for a few minutes at Piti, far less than the 15 minutes of the intent: the till shows its own
-- expiry and can ask for a new QR (the intent and its charge stay the same). expires_at is the sale's window, unchanged.
alter table payment_intents add column qr_expires_at timestamptz;

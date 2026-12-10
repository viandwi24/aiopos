-- PKG-03: a second payment provider behind the same adapter, routing with a fallback, and
-- reconciliation of the provider's settlement data against the QRIS intents.
-- Design: docs/specs/payments.md (PKG-03) and docs/architecture/payments.md sections 6 and 7.
-- Expand only. Not mirrored in docs/architecture/schema.sql, like 0003 onwards.
-- Money stays integer rupiah. Reconciliation never changes a payment or an intent: a mismatch is
-- settled by a note row (append only).

-- 1. payment_routes (0001) holds the route of a business and a QRIS method: priority 1 is the
--    primary provider, priority 2 the optional fallback. fallback_on says when the fallback may be
--    used (payments.md section 6). No row = the server default provider (PAYMENT_PROVIDER).
alter table payment_routes add column fallback_on text not null default 'failure'
    check (fallback_on in ('failure', 'failure_or_timeout'));
alter table payment_routes add column updated_at timestamptz not null default now();

-- 2. One row per provider attempt to make the charge of an intent: why an intent moved to the fallback.
--    Append only. outcome: charged (a charge exists), failed (the provider surely made none),
--    unknown (timeout or a dropped connection: a charge may exist), unknown_cancelled (as unknown, but
--    the provider confirmed the cancel, so a fallback is safe).
create table payment_intent_attempts (
    id              uuid primary key,
    business_id     uuid not null references businesses (id),
    intent_id       uuid not null,
    seq             smallint not null check (seq between 1 and 20),
    provider_code   text not null check (char_length(provider_code) between 1 and 40),
    role            text not null check (role in ('primary', 'fallback')),
    outcome         text not null check (outcome in ('charged', 'failed', 'unknown', 'unknown_cancelled')),
    detail          text check (detail is null or char_length(detail) <= 200),
    created_at      timestamptz not null default now(),
    unique (business_id, id),
    unique (business_id, intent_id, seq),
    foreign key (business_id, intent_id) references payment_intents (business_id, id)
);

-- 3. The intent keeps its id when it moves to the fallback; only provider_code changes, and only while
--    no charge exists (provider_ref is null) and the intent is still pending. Everything else of the
--    0026 guard stays.
create or replace function payment_intents_guard() returns trigger
    language plpgsql
    as $$
    begin
        if tg_op = 'DELETE' then
            raise exception 'payment_intents rows are never deleted' using errcode = 'P0001';
        end if;
        if new.business_id <> old.business_id or new.outlet_id <> old.outlet_id or new.device_id <> old.device_id
           or new.order_id is distinct from old.order_id or new.method_code <> old.method_code
           or (new.provider_code <> old.provider_code
               and not (old.status = 'pending' and new.status = 'pending' and old.provider_ref is null))
           or (new.provider_code <> old.provider_code and new.provider_ref is distinct from old.provider_ref)
           or new.amount <> old.amount
           or (old.provider_ref is not null and new.provider_ref is distinct from old.provider_ref)
           or new.created_by <> old.created_by or new.created_at <> old.created_at then
            raise exception 'payment intent facts never change' using errcode = 'P0001';
        end if;
        if old.payment_id is not null and new.payment_id is distinct from old.payment_id then
            raise exception 'payment intent is already used' using errcode = 'P0001';
        end if;
        if old.status = 'captured' and new.status <> 'captured' then
            raise exception 'a captured payment intent stays captured' using errcode = 'P0001';
        end if;
        if old.status in ('expired', 'cancelled', 'failed') and new.status not in (old.status, 'captured') then
            raise exception 'a closed payment intent only becomes captured' using errcode = 'P0001';
        end if;
        return new;
    end
    $$;

-- 4. Settlement data from a provider. A batch is one import (a CSV file or a pull from the adapter);
--    its period is the paid_at window it covers, which decides whether a POS payment without a line is
--    "missing in provider" (inside the window) or merely "unsettled" (outside any window).
create table payment_settlement_batches (
    id              uuid primary key,
    business_id     uuid not null references businesses (id),
    provider_code   text not null check (char_length(provider_code) between 1 and 40),
    source          text not null check (source in ('file', 'pull')),
    period_from     timestamptz not null,
    period_to       timestamptz not null,
    line_count      integer not null check (line_count >= 0),
    gross_total     bigint not null check (gross_total >= 0),
    fee_total       bigint not null check (fee_total >= 0),
    net_total       bigint not null check (net_total >= 0),
    imported_by     uuid not null,
    imported_at     timestamptz not null default now(),
    unique (business_id, id),
    foreign key (business_id, imported_by) references memberships (business_id, id)
);
create index payment_settlement_batches_provider on payment_settlement_batches (business_id, provider_code, period_from);

-- One row per settled transaction, exactly as the provider reported it. fee is the provider's number,
-- never computed here; the service refuses a line whose net is not gross minus fee. One line per
-- (provider, provider_ref): importing the same file twice adds nothing.
create table payment_settlement_lines (
    id              uuid primary key,
    business_id     uuid not null references businesses (id),
    batch_id        uuid not null,
    provider_code   text not null check (char_length(provider_code) between 1 and 40),
    provider_ref    text not null check (char_length(provider_ref) between 1 and 100),
    paid_at         timestamptz not null,
    settlement_date date not null,
    gross           bigint not null check (gross > 0),
    fee             bigint not null check (fee >= 0),
    net             bigint not null check (net >= 0),
    created_at      timestamptz not null default now(),
    unique (business_id, id),
    unique (business_id, provider_code, provider_ref),
    foreign key (business_id, batch_id) references payment_settlement_batches (business_id, id)
);
create index payment_settlement_lines_date on payment_settlement_lines (business_id, settlement_date);
create index payment_settlement_lines_paid on payment_settlement_lines (business_id, provider_code, paid_at);

-- 5. How a mismatch was settled: a note, optionally linked to an intent, a payment or an order. Append
--    only, many per transaction; the payments themselves are never touched.
create table payment_reconciliation_notes (
    id              uuid primary key,
    business_id     uuid not null references businesses (id),
    provider_code   text not null check (char_length(provider_code) between 1 and 40),
    provider_ref    text not null check (char_length(provider_ref) between 1 and 100),
    status          text not null check (status in ('matched', 'amount_mismatch', 'missing_in_pos', 'missing_in_provider', 'unsettled')),
    note            text not null check (char_length(note) between 1 and 200),
    intent_id       uuid,
    payment_id      uuid,
    order_id        uuid,
    created_by      uuid not null,
    created_at      timestamptz not null default now(),
    unique (business_id, id),
    foreign key (business_id, intent_id) references payment_intents (business_id, id),
    foreign key (business_id, payment_id) references payments (business_id, id),
    foreign key (business_id, order_id) references orders (business_id, id),
    foreign key (business_id, created_by) references memberships (business_id, id)
);
create index payment_reconciliation_notes_ref on payment_reconciliation_notes (business_id, provider_code, provider_ref, created_at desc);

do $$
declare t text;
begin
    foreach t in array array['payment_intent_attempts', 'payment_settlement_batches', 'payment_settlement_lines', 'payment_reconciliation_notes'] loop
        execute format('alter table %I enable row level security', t);
        execute format('alter table %I force row level security', t);
        execute format('create policy tenant_isolation on %I using (business_id = app_business_id()) with check (business_id = app_business_id())', t);
        execute format('create trigger %I before update or delete on %I for each row execute function forbid_change()', t || '_append_only', t);
    end loop;
end
$$;

-- 6. The match of POS intents with settlement lines, computed when read so it can never go stale.
--    security_invoker: the caller's role and RLS apply to the tables underneath.
--    status: matched (same gross), amount_mismatch (different), missing_in_pos (a line without a captured
--    intent), missing_in_provider (a captured intent inside the window of an imported batch, no line),
--    unsettled (a captured intent no batch covers yet: not settled, not a difference).
create view payment_reconciliation with (security_invoker = true) as
    with pos as (
        select business_id, provider_code, provider_ref, id as intent_id, order_id, outlet_id, payment_id,
               captured_amount, captured_at
        from payment_intents
        where status = 'captured' and provider_ref is not null
    ), lines as (
        select business_id, id as line_id, provider_code, provider_ref, paid_at, settlement_date, gross, fee, net
        from payment_settlement_lines
    )
    select coalesce(l.business_id, p.business_id) as business_id,
           coalesce(l.provider_code, p.provider_code) as provider_code,
           coalesce(l.provider_ref, p.provider_ref) as provider_ref,
           case
               when l.line_id is null then
                   case when exists (
                       select 1 from payment_settlement_batches b
                       where b.business_id = p.business_id and b.provider_code = p.provider_code
                         and p.captured_at between b.period_from and b.period_to)
                   then 'missing_in_provider' else 'unsettled' end
               when p.intent_id is null then 'missing_in_pos'
               when l.gross = p.captured_amount then 'matched'
               else 'amount_mismatch'
           end as status,
           coalesce(l.paid_at, p.captured_at) as event_at,
           l.settlement_date, l.gross as provider_gross, l.fee as provider_fee, l.net as provider_net,
           p.captured_amount as pos_amount, p.intent_id, p.order_id, p.outlet_id, p.payment_id
    from lines l
    full outer join pos p
        on p.business_id = l.business_id and p.provider_code = l.provider_code and p.provider_ref = l.provider_ref;

-- 7. The mock providers' own ledger (their settlement "API") is read from the inbox of one business.
create index payment_webhook_inbox_business on payment_webhook_inbox (business_id, provider_code, received_at)
    where business_id is not null;

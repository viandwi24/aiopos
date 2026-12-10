-- Dynamic QRIS through a provider adapter (CORE-17) and orphan payments (US-064).
-- Design: docs/specs/payments.md (CORE-17, US-064) and docs/architecture/payments.md section 3.
-- Expand only: new columns, a lookup policy, a guard trigger, one new table, the "qris" method.
-- Not mirrored in docs/architecture/schema.sql (which stays equal to 0001 + 0002), like 0003 onwards.

-- 1. payment_intents (0001) gets what the flow needs.
--    captured_amount: the amount the provider says it took (rule 4: it may differ from amount).
--    closed_at: when it was cancelled, expired or failed. late_capture: money arrived after that,
--    which makes it an orphan payment (CORE-17 rule 6). updated_at: for the admin list.
alter table payment_intents add column captured_amount bigint check (captured_amount > 0);
alter table payment_intents add column closed_at timestamptz;
alter table payment_intents add column late_capture boolean not null default false;
alter table payment_intents add column updated_at timestamptz not null default now();
alter table payment_intents add constraint payment_intents_captured_amount
    check ((status = 'captured') = (captured_amount is not null and captured_at is not null));

create index payment_intents_created on payment_intents (business_id, created_at desc, id desc);
create index payment_intents_unattached on payment_intents (business_id, captured_at)
    where status = 'captured' and payment_id is null;
-- One intent pays at most one payment, and one payment uses at most one intent ("not already used").
create unique index payment_intents_payment on payment_intents (business_id, payment_id) where payment_id is not null;
create unique index payments_intent on payments (business_id, intent_id) where intent_id is not null;

-- An intent is never deleted. Its facts (who, for what, how much, which provider charge) never
-- change; status only moves forward: pending -> captured | expired | cancelled | failed, and a
-- closed intent may still become captured (late money, an orphan). payment_id is set once.
create or replace function payment_intents_guard() returns trigger
    language plpgsql
    as $$
    begin
        if tg_op = 'DELETE' then
            raise exception 'payment_intents rows are never deleted' using errcode = 'P0001';
        end if;
        if new.business_id <> old.business_id or new.outlet_id <> old.outlet_id or new.device_id <> old.device_id
           or new.order_id is distinct from old.order_id or new.method_code <> old.method_code
           or new.provider_code <> old.provider_code or new.amount <> old.amount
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

create trigger payment_intents_guard
    before update or delete on payment_intents
    for each row execute function payment_intents_guard();

-- 2. Webhooks arrive before the business is known. The handler finds the intent through this
--    read-only lookup (tenant.LookupTx with the provider and its charge reference, both set only
--    by the webhook handler after the signature is verified); the business comes from the intent,
--    never from the notification body. Then the work runs in tenant.Tx of that business.
drop policy if exists payment_intent_provider_lookup on payment_intents;
create policy payment_intent_provider_lookup on payment_intents for select
    using (provider_code = nullif(current_setting('app.payment_provider', true), '')
           and provider_ref = nullif(current_setting('app.payment_provider_ref', true), ''));

-- The inbox (0001, global, no RLS) remembers which business and intent a notification was for.
alter table payment_webhook_inbox add column business_id uuid;
alter table payment_webhook_inbox add column intent_id uuid;
create index payment_webhook_inbox_unprocessed on payment_webhook_inbox (received_at) where processed_at is null;

-- 3. How an orphan payment was settled by the owner (US-064). Append only: one row per intent,
--    never changed or deleted. "linked" points at the payment made on the chosen order.
create table payment_orphan_resolutions (
    id              uuid primary key,
    business_id     uuid not null references businesses (id),
    intent_id       uuid not null,
    action          text not null check (action in ('linked', 'refunded_outside')),
    order_id        uuid,
    payment_id      uuid,
    note            text check (note is null or char_length(note) <= 200),
    resolved_by     uuid not null,
    resolved_at     timestamptz not null default now(),
    unique (business_id, id),
    unique (business_id, intent_id),
    foreign key (business_id, intent_id) references payment_intents (business_id, id),
    foreign key (business_id, order_id) references orders (business_id, id),
    foreign key (business_id, payment_id) references payments (business_id, id),
    foreign key (business_id, resolved_by) references memberships (business_id, id),
    check ((action = 'linked') = (order_id is not null and payment_id is not null))
);

alter table payment_orphan_resolutions enable row level security;
alter table payment_orphan_resolutions force row level security;
create policy tenant_isolation on payment_orphan_resolutions
    using (business_id = app_business_id()) with check (business_id = app_business_id());

create trigger payment_orphan_resolutions_append_only before update or delete on payment_orphan_resolutions
    for each row execute function forbid_change();

-- 4. The QRIS payment method for every business, switched off: it works only once a provider is
--    configured (PAYMENT_PROVIDER), so the owner switches it on in Metode bayar. A disabled method
--    is not served to tablets, so no change_log rows are needed here.
create or replace function default_payment_methods() returns trigger
    language plpgsql
    as $$
    begin
        insert into payment_methods (business_id, code, name, kind, enabled, sort) values
            (new.business_id, 'cash', 'Tunai', 'cash', true, 0),
            (new.business_id, 'card', 'Kartu (EDC)', 'manual', true, 1),
            (new.business_id, 'transfer', 'Transfer', 'manual', true, 2),
            (new.business_id, 'receivable', 'Kasbon', 'receivable', true, 3),
            (new.business_id, 'qris', 'QRIS', 'qris', false, 4)
        on conflict (business_id, code) do nothing;
        return null;
    end
    $$;

alter table business_settings no force row level security;
alter table payment_methods no force row level security;

insert into payment_methods (business_id, code, name, kind, enabled, sort)
select s.business_id, 'qris', 'QRIS', 'qris', false,
       coalesce((select max(pm.sort) + 1 from payment_methods pm where pm.business_id = s.business_id), 0)
from business_settings s
on conflict (business_id, code) do nothing;

alter table business_settings force row level security;
alter table payment_methods force row level security;

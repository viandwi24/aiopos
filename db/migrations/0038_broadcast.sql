-- Module crm.broadcast (MOD-10 Broadcast WhatsApp): marketing consent, campaigns and per-recipient results.
-- Spec: docs/specs/modules/crm-broadcast.md. The module owns these tables (module-system.md section 3.1).
-- Nothing is deleted: consent history only grows (ADR-0007 spirit), a campaign is cancelled, never removed.
-- Expand only. Not mirrored in docs/architecture/schema.sql, like 0003 to 0034.

-- One row per business; no row means the defaults (placeholder wording, flagged "not reviewed" in the admin).
create table broadcast_settings (
    business_id     uuid primary key references businesses (id),
    consent_wording text        not null check (length(btrim(consent_wording)) between 1 and 600),
    footer          text        not null check (length(btrim(footer)) between 1 and 300),
    updated_at      timestamptz not null default now()
);

-- The digits wa.me wants (docs/specs/receipts.md, "Tautan WhatsApp (Q4)"): digits only, 0... or 8... becomes 62...,
-- 9 to 15 digits, else null. broadcast/message.go waPhone applies the same rule; keep them equal. A consent is
-- bound to this value, so a customer whose phone changes is no longer opted in (review wave 8, M2).
create function broadcast_wa_phone(p text) returns text
    language sql immutable parallel safe
as $$
    select case when length(n.v) between 9 and 15 then n.v end
    from (select regexp_replace(coalesce(p, ''), '[^0-9]', '', 'g') as d) a,
         lateral (select case when a.d like '0%' then '62' || substr(a.d, 2)
                              when a.d like '8%' then '62' || a.d
                              else a.d end as v) n
$$;

-- Current marketing consent of a customer, for the phone number it was given for. No row = never asked = may not
-- be messaged. opted_in counts only while phone_digits equals the customer's phone now (broadcast_wa_phone).
create table broadcast_consents (
    business_id     uuid        not null references businesses (id),
    customer_id     uuid        not null,
    status          text        not null check (status in ('opted_in', 'opted_out')),
    source          text        not null check (source in ('staff', 'link', 'stop_reply', 'unsubscribe_link', 'owner')),
    consented_at    timestamptz,
    opted_out_at    timestamptz,
    wording_snapshot text,
    phone_digits    text,
    recorded_by     uuid,
    updated_at      timestamptz not null default now(),
    primary key (business_id, customer_id),
    check (status <> 'opted_in' or phone_digits is not null),
    foreign key (business_id, customer_id) references customers (business_id, id),
    foreign key (business_id, recorded_by) references memberships (business_id, id)
);
create index broadcast_consents_status on broadcast_consents (business_id, status);

-- Append-only history of consent changes (who agreed to what, when, through which door).
create table broadcast_consent_events (
    id              uuid primary key,
    business_id     uuid        not null references businesses (id),
    customer_id     uuid        not null,
    kind            text        not null check (kind in ('opt_in', 'opt_out')),
    source          text        not null check (source in ('staff', 'link', 'stop_reply', 'unsubscribe_link', 'owner')),
    wording_snapshot text,
    recorded_by     uuid,
    created_at      timestamptz not null default now(),
    unique (business_id, id),
    foreign key (business_id, customer_id) references customers (business_id, id),
    foreign key (business_id, recorded_by) references memberships (business_id, id)
);
create index broadcast_consent_events_customer on broadcast_consent_events (business_id, customer_id, created_at desc);

-- Campaigns. segment holds the filters as the owner set them; they are evaluated when recipients are made.
create table broadcast_campaigns (
    id              uuid primary key,
    business_id     uuid        not null references businesses (id),
    name            text        not null check (length(btrim(name)) between 1 and 80),
    body            text        not null check (length(btrim(body)) between 1 and 1000),
    segment         jsonb       not null default '{}' check (jsonb_typeof(segment) = 'object'),
    mode            text        not null check (mode in ('manual', 'mock')),
    status          text        not null default 'draft' check (status in ('draft', 'scheduled', 'sending', 'done', 'cancelled')),
    scheduled_at    timestamptz,
    started_at      timestamptz,
    finished_at     timestamptz,
    created_by      uuid,
    created_at      timestamptz not null default now(),
    updated_at      timestamptz not null default now(),
    unique (business_id, id),
    foreign key (business_id, created_by) references memberships (business_id, id)
);
create index broadcast_campaigns_business on broadcast_campaigns (business_id, created_at desc);
create index broadcast_campaigns_work on broadcast_campaigns (business_id, status) where status in ('scheduled', 'sending');

-- One row per (campaign, customer): the dedupe key of every send. No phone number or rendered text is copied
-- here; both are read from the customer and the campaign when the message is made.
create table broadcast_recipients (
    id              uuid primary key,
    business_id     uuid        not null references businesses (id),
    campaign_id     uuid        not null,
    customer_id     uuid        not null,
    status          text        not null default 'pending' check (status in ('pending', 'sent', 'delivered', 'read', 'failed', 'skipped')),
    skip_reason     text        check (skip_reason in ('opted_out', 'no_consent', 'no_phone', 'cancelled', 'archived')),
    error_code      text        check (length(error_code) <= 100),
    provider_ref    text        check (length(provider_ref) <= 200),
    sent_at         timestamptz,
    delivered_at    timestamptz,
    read_at         timestamptz,
    failed_at       timestamptz,
    created_at      timestamptz not null default now(),
    updated_at      timestamptz not null default now(),
    unique (business_id, id),
    unique (business_id, campaign_id, customer_id),
    foreign key (business_id, campaign_id) references broadcast_campaigns (business_id, id),
    foreign key (business_id, customer_id) references customers (business_id, id)
);
create index broadcast_recipients_pending on broadcast_recipients (business_id, campaign_id) where status = 'pending';
create index broadcast_recipients_customer on broadcast_recipients (business_id, customer_id) where status = 'pending';
create unique index broadcast_recipients_ref on broadcast_recipients (provider_ref) where provider_ref is not null;

alter table broadcast_settings enable row level security;
alter table broadcast_settings force row level security;
create policy tenant_isolation on broadcast_settings
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table broadcast_consents enable row level security;
alter table broadcast_consents force row level security;
create policy tenant_isolation on broadcast_consents
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table broadcast_consent_events enable row level security;
alter table broadcast_consent_events force row level security;
create policy tenant_isolation on broadcast_consent_events
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table broadcast_campaigns enable row level security;
alter table broadcast_campaigns force row level security;
create policy tenant_isolation on broadcast_campaigns
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table broadcast_recipients enable row level security;
alter table broadcast_recipients force row level security;
create policy tenant_isolation on broadcast_recipients
    using (business_id = app_business_id()) with check (business_id = app_business_id());

-- A webhook whose signature checked out knows only the provider and its message reference. This function answers
-- (business, recipient) for that pair and nothing else: the pattern of 0025 and 0032. The policy applies only to
-- the migrating owner, only while app.broadcast_lookup is on, and the function switches it on for its own duration.
do $$
begin
    execute format(
        'create policy broadcast_recipient_lookup on broadcast_recipients for select to %I using (current_setting(''app.broadcast_lookup'', true) = ''on'')',
        current_user);
end
$$;

create function broadcast_recipient_lookup(p_provider_ref text)
    returns table (business_id uuid, recipient_id uuid)
    language plpgsql volatile security definer
    set search_path = pg_catalog, public
as $$
declare
    prior text := current_setting('app.broadcast_lookup', true);
begin
    perform set_config('app.broadcast_lookup', 'on', true);
    return query
        select r.business_id, r.id from public.broadcast_recipients r where r.provider_ref = p_provider_ref;
    perform set_config('app.broadcast_lookup', coalesce(prior, ''), true);
end
$$;

revoke all on function broadcast_recipient_lookup(text) from public;
grant execute on function broadcast_recipient_lookup(text) to pos_app;

-- 0033: subscription billing and plan limits (docs/specs/billing.md, ADR-less: Tahap 2 of the roadmap).
-- Expand only. Not mirrored in docs/architecture/schema.sql, like 0003 to 0030.
--
-- Prices are NOT decided (docs/delivery/open-questions.md Q8): no price is seeded for Tumbuh or for any
-- module. A null price means "harga belum ditetapkan" and nothing can be invoiced for it. The limits of
-- the free plan are the Q7 recommendation, kept as data so they can change without a release.

-- 1. Plan catalogue: global configuration, read by every business, written only by the platform
--    admin (the owner role: pos_app has SELECT only, below). null limit = unlimited.
create table billing_plans (
    key                     text primary key check (key in ('free', 'grow')),
    name                    text not null,
    price_per_outlet        bigint check (price_per_outlet is null or price_per_outlet >= 0),
    max_outlets             integer check (max_outlets is null or max_outlets >= 1),
    max_users               integer check (max_users is null or max_users >= 1),
    max_devices_per_outlet  integer check (max_devices_per_outlet is null or max_devices_per_outlet >= 1),
    report_months           integer check (report_months is null or report_months >= 1),
    trial_days              integer not null default 0 check (trial_days between 0 and 90),
    updated_at              timestamptz not null default now()
);

insert into billing_plans (key, name, price_per_outlet, max_outlets, max_users, max_devices_per_outlet, report_months, trial_days)
values ('free', 'Gratis', 0, 1, 2, 2, 12, 0),
       ('grow', 'Tumbuh', null, null, null, null, null, 14);

-- 2. Module prices: one row per priced module. No row (or null price) = harga belum ditetapkan. trial_days
--    null = the default of 14 days (docs/product/pricing-and-packaging.md section 2).
create table billing_module_prices (
    module_key  text primary key,
    price       bigint check (price is null or price >= 0),
    trial_days  integer check (trial_days is null or trial_days between 0 and 90),
    updated_at  timestamptz not null default now()
);

revoke insert, update, delete, truncate on billing_plans, billing_module_prices from pos_app;

-- 3. A module may be paid up to a date. null = not metered (a module that was switched on before billing
--    existed, or never had a trial and no price): it runs until switched off. A passed date counts as
--    disabled, like a passed trial (platform ActiveKeys).
alter table business_modules add column paid_until timestamptz;

-- 4. One subscription row per business, created by the first trial or payment. No row = what
--    businesses.plan says (the pilot businesses) with no end date.
create table billing_subscriptions (
    business_id     uuid primary key references businesses (id),
    plan            text not null default 'free' check (plan in ('free', 'grow')),
    trial_ends_at   timestamptz,
    trial_used      boolean not null default false,
    paid_until      timestamptz,
    outlets_billed  integer not null default 1 check (outlets_billed >= 1),
    created_at      timestamptz not null default now(),
    updated_at      timestamptz not null default now(),
    check (trial_used or trial_ends_at is null)
);

-- 5. Invoices: append-only (ADR-0007 spirit). A row is created "issued" and leaves that status once,
--    for paid or void. Nothing is deleted or edited; the guard below enforces it.
create table billing_invoices (
    id              uuid primary key,
    business_id     uuid not null references businesses (id),
    number          text not null,
    kind            text not null check (kind in ('plan', 'module')),
    subject         text not null check (length(subject) between 1 and 100),
    outlets         integer check (outlets is null or outlets >= 1),
    unit_price      bigint not null check (unit_price > 0),
    amount          bigint not null check (amount > 0),
    status          text not null default 'issued' check (status in ('issued', 'paid', 'void')),
    provider        text not null check (length(provider) between 1 and 40),
    provider_ref    text not null check (length(provider_ref) between 1 and 100),
    issued_at       timestamptz not null default now(),
    paid_at         timestamptz,
    voided_at       timestamptz,
    unique (business_id, id),
    unique (business_id, number),
    unique (provider, provider_ref),
    check ((status = 'paid') = (paid_at is not null)),
    check ((status = 'void') = (voided_at is not null)),
    check (kind <> 'plan' or outlets is not null)
);
create index billing_invoices_business on billing_invoices (business_id, issued_at desc);
-- One open invoice per thing being bought: asking again returns it instead of making a second one.
create unique index billing_invoices_one_open on billing_invoices (business_id, kind, subject) where status = 'issued';

-- 6. The money received for an invoice. Append-only; unique per invoice (an invoice is paid once) and per
--    provider event (a repeated notification changes nothing). period_* is what the payment bought.
create table billing_invoice_payments (
    id                  uuid primary key,
    business_id         uuid not null references businesses (id),
    invoice_id          uuid not null,
    provider            text not null,
    provider_event_id   text not null check (length(provider_event_id) between 1 and 100),
    amount              bigint not null check (amount > 0),
    paid_at             timestamptz not null,
    period_start        timestamptz not null,
    period_end          timestamptz not null,
    created_at          timestamptz not null default now(),
    unique (business_id, id),
    unique (business_id, invoice_id),
    unique (provider, provider_event_id),
    foreign key (business_id, invoice_id) references billing_invoices (business_id, id),
    check (period_end > period_start)
);

-- 6b. A signed "paid" notification that cannot be applied: the invoice is void or already paid by another event,
--     or the amount differs. The money may have moved at the provider, so it is never dropped: it is kept here,
--     append-only, with the reason, and shown to the owner. One row per provider event.
create table billing_unmatched_payments (
    id                  uuid primary key,
    business_id         uuid not null references businesses (id),
    invoice_id          uuid not null,
    provider            text not null,
    provider_event_id   text not null check (length(provider_event_id) between 1 and 100),
    provider_ref        text not null,
    amount              bigint not null check (amount > 0),
    invoice_amount      bigint not null check (invoice_amount > 0),
    reason              text not null check (reason in ('invoice_void', 'invoice_paid', 'amount_mismatch')),
    paid_at             timestamptz not null,
    created_at          timestamptz not null default now(),
    unique (business_id, id),
    unique (provider, provider_event_id),
    foreign key (business_id, invoice_id) references billing_invoices (business_id, id)
);
create index billing_unmatched_payments_business on billing_unmatched_payments (business_id, created_at desc);

create function billing_invoices_guard() returns trigger
    language plpgsql
    as $$
    begin
        if tg_op = 'DELETE' then
            raise exception 'invoices are never deleted' using errcode = 'P0001';
        end if;
        if new.id <> old.id or new.business_id <> old.business_id or new.number <> old.number
           or new.kind <> old.kind or new.subject <> old.subject or new.outlets is distinct from old.outlets
           or new.unit_price <> old.unit_price or new.amount <> old.amount or new.provider <> old.provider
           or new.provider_ref <> old.provider_ref or new.issued_at <> old.issued_at
           or (old.status <> 'issued' and (new.status <> old.status or new.paid_at is distinct from old.paid_at
                                           or new.voided_at is distinct from old.voided_at)) then
            raise exception 'an invoice only leaves issued once' using errcode = 'P0001';
        end if;
        return new;
    end
    $$;

create trigger billing_invoices_guard
    before update or delete on billing_invoices
    for each row execute function billing_invoices_guard();

create trigger billing_invoice_payments_append_only
    before update or delete on billing_invoice_payments
    for each row execute function forbid_change();

create trigger billing_unmatched_payments_append_only
    before update or delete on billing_unmatched_payments
    for each row execute function forbid_change();

alter table billing_subscriptions enable row level security;
alter table billing_subscriptions force row level security;
create policy tenant_isolation on billing_subscriptions
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table billing_invoices enable row level security;
alter table billing_invoices force row level security;
create policy tenant_isolation on billing_invoices
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table billing_invoice_payments enable row level security;
alter table billing_invoice_payments force row level security;
create policy tenant_isolation on billing_invoice_payments
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table billing_unmatched_payments enable row level security;
alter table billing_unmatched_payments force row level security;
create policy tenant_isolation on billing_unmatched_payments
    using (business_id = app_business_id()) with check (business_id = app_business_id());

-- 7. A signed provider notification names an invoice by the provider reference, before the business is
--    known. Same pattern as scan_business_ids() (0025): a SELECT-only policy that applies only to the
--    owner role, switched on by a SECURITY DEFINER function for its own duration. pos_app can only
--    call the function, which returns the business id of ONE invoice and nothing else.
do $$
begin
    execute format(
        'create policy billing_invoice_scan on billing_invoices for select to %I using (current_setting(''app.billing_scan'', true) = ''on'')',
        current_user);
end
$$;

create function billing_invoice_business(p_provider text, p_ref text) returns uuid
    language plpgsql volatile security definer
    set search_path = pg_catalog, public
as $$
declare
    prior text := current_setting('app.billing_scan', true);
    biz uuid;
begin
    perform set_config('app.billing_scan', 'on', true);
    select i.business_id into biz from public.billing_invoices i where i.provider = p_provider and i.provider_ref = p_ref;
    perform set_config('app.billing_scan', coalesce(prior, ''), true);
    return biz;
end
$$;

revoke all on function billing_invoice_business(text, text) from public;
grant execute on function billing_invoice_business(text, text) to pos_app;

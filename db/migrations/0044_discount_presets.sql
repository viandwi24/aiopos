-- PAR-02 Diskon siap pakai (master diskon): named discounts the owner prepares and the cashier picks in the
-- discount dialog. Spec: docs/specs/sales.md (CORE-12, Diskon siap pakai). Expand only. Not mirrored in
-- docs/architecture/schema.sql, like 0003 onwards.
--
-- A preset only pre-fills a normal discount (kind, value, reason "preset:<name>"). Nothing about how an amount
-- is computed changes, and the server never reads this table when it checks a sale (order.complete): the
-- discount arrives as an ordinary order_discounts row and is judged by the giver's own limit (CORE-12 rule 3).
-- Presets are never deleted: "archived_at" retires one (ADR-0007 spirit); "enabled" is the owner's switch.

create table discount_presets (
    id          uuid        not null,
    business_id uuid        not null references businesses (id),
    name        text        not null check (char_length(name) between 1 and 60),
    kind        text        not null check (kind in ('percent', 'amount')),
    -- percent: basis points 1..10000 (1000 = 10%); amount: whole rupiah >= 1 (same as order_discounts.value).
    value       bigint      not null check (value >= 1),
    scope       text        not null default 'both' check (scope in ('order', 'line', 'both')),
    enabled     boolean     not null default true,
    sort        integer     not null default 0,
    archived_at timestamptz,
    created_at  timestamptz not null default now(),
    updated_at  timestamptz not null default now(),
    primary key (business_id, id),
    check (kind <> 'percent' or value <= 10000)
);
-- One live preset per name (case-insensitive); an archived one frees its name.
create unique index discount_presets_name on discount_presets (business_id, lower(name)) where archived_at is null;
create index discount_presets_sort on discount_presets (business_id, sort, name);

alter table discount_presets enable row level security;
alter table discount_presets force row level security;
create policy tenant_isolation on discount_presets
    using (business_id = app_business_id()) with check (business_id = app_business_id());

create trigger discount_presets_no_delete before delete on discount_presets
    for each row execute function forbid_change();

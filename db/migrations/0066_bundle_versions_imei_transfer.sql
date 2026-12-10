-- PAR-17 and PAR-20 follow-up. Spec: docs/specs/modules/retail-bundles.md, docs/specs/modules/retail-imei.md.
-- 1. Bundle content versions. Every save or removal of a bundle writes one immutable version (and its items); stock
--    for a sale is taken under the version valid at the order's created_at (client time), so a late offline sale
--    after an edit still takes the OLD contents. bundles_items stays the "current" copy that sync serves.
-- 2. IMEI units that move between outlets: a new event 'transferred' with where it left and the core transfer it
--    belongs to. Expand only (new tables, nullable columns, a widened check).

create table bundles_versions (
    id          uuid        primary key,
    business_id uuid        not null references businesses (id),
    product_id  uuid        not null,
    version     integer     not null check (version >= 1),
    removed     boolean     not null default false,
    valid_from  timestamptz not null,
    created_by  uuid,
    created_at  timestamptz not null default now(),
    unique (business_id, id),
    unique (business_id, product_id, version),
    foreign key (business_id, product_id) references bundles_products (business_id, product_id)
);
create index bundles_versions_at on bundles_versions (business_id, product_id, valid_from);

create table bundles_version_items (
    business_id          uuid    not null references businesses (id),
    version_id           uuid    not null,
    component_variant_id uuid    not null,
    qty                  integer not null check (qty between 1 and 1000),
    sort                 integer not null default 0,
    primary key (business_id, version_id, component_variant_id),
    foreign key (business_id, version_id) references bundles_versions (business_id, id),
    foreign key (business_id, component_variant_id) references product_variants (business_id, id)
);

-- Existing bundles: version 1 holds today's items, valid from the row's creation (a sale before it uses it too:
-- the first version covers all earlier time); a removed bundle gets a closing version at its archive time.
insert into bundles_versions (id, business_id, product_id, version, removed, valid_from)
select uuidv7(), business_id, product_id, 1, false, created_at from bundles_products;
insert into bundles_version_items (business_id, version_id, component_variant_id, qty, sort)
select i.business_id, v.id, i.component_variant_id, i.qty, i.sort
from bundles_items i
join bundles_versions v on v.business_id = i.business_id and v.product_id = i.product_id and v.version = 1;
insert into bundles_versions (id, business_id, product_id, version, removed, valid_from)
select uuidv7(), business_id, product_id, 2, true, greatest(archived_at, created_at + interval '1 microsecond')
from bundles_products where archived_at is not null;

create trigger bundles_versions_append_only
    before update or delete on bundles_versions
    for each row execute function forbid_change();
create trigger bundles_version_items_append_only
    before update or delete on bundles_version_items
    for each row execute function forbid_change();

alter table bundles_versions enable row level security;
alter table bundles_versions force row level security;
create policy tenant_isolation on bundles_versions
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table bundles_version_items enable row level security;
alter table bundles_version_items force row level security;
create policy tenant_isolation on bundles_version_items
    using (business_id = app_business_id()) with check (business_id = app_business_id());

-- 2. imei_events: where a unit came from and the core stock transfer it moved with.
alter table imei_events add column from_outlet_id uuid;
alter table imei_events add column transfer_id uuid;
alter table imei_events add foreign key (business_id, from_outlet_id) references outlets (business_id, id);
alter table imei_events drop constraint imei_events_event_check;
alter table imei_events add constraint imei_events_event_check
    check (event in ('received', 'sold', 'returned', 'restocked', 'conflict', 'transferred'));
-- A unit moves once per transfer id: a resend of the same request cannot write a second event.
create unique index imei_events_transfer_once on imei_events (business_id, unit_id, transfer_id) where event = 'transferred';

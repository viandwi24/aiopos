-- Commission tiers get an effective-from month (review finding 3): editing the tiers of a group writes a new
-- version that applies from that month on, so the bonus of a past month never changes. A version is the pair
-- (group_id, effective_from); commission_tier_sets holds one row per version so that "no tiers from this month"
-- (an empty version) is representable. Legacy tiers become the version effective from the epoch.

alter table commission_tiers add column effective_from date not null default date '1970-01-01';
-- The old key (group, min_base) forbade the same target in two versions; it is now per version.
alter table commission_tiers drop constraint commission_tiers_business_id_group_id_min_base_key;
alter table commission_tiers add constraint commission_tiers_version_min_base_key
    unique (business_id, group_id, effective_from, min_base);

create table commission_tier_sets (
    id             uuid primary key,
    business_id    uuid        not null references businesses (id),
    group_id       uuid        not null,
    effective_from date        not null, -- first day of a month (the service enforces it)
    created_at     timestamptz not null default now(),
    unique (business_id, id),
    unique (business_id, group_id, effective_from),
    foreign key (business_id, group_id) references commission_groups (business_id, id)
);

insert into commission_tier_sets (id, business_id, group_id, effective_from)
select gen_random_uuid(), business_id, group_id, date '1970-01-01'
from commission_tiers group by business_id, group_id;

alter table commission_tier_sets enable row level security;
alter table commission_tier_sets force row level security;
create policy tenant_isolation on commission_tier_sets
    using (business_id = app_business_id()) with check (business_id = app_business_id());

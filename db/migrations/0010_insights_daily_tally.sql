-- Module insights.daily_tally (issue #42): sales count and revenue per outlet and hour.
-- The module owns this table and nothing else touches it (module-system.md section 3.1: module
-- tables carry the module's prefix, business_id and row level security).
-- Hours are UTC. The reader converts to the business time zone, so a change of zone never rewrites data.
-- Revenue is order.paid "total" in rupiah: gross, before void and refund (neither is published yet).
-- Not mirrored in docs/architecture/schema.sql (which stays equal to 0001 + 0002), like 0003 to 0006.

create table insights_daily_tally (
    business_id  uuid        not null references businesses (id),
    outlet_id    uuid        not null,
    hour_start   timestamptz not null,
    order_count  bigint      not null default 0 check (order_count >= 0),
    revenue      bigint      not null default 0,
    primary key (business_id, outlet_id, hour_start),
    foreign key (business_id, outlet_id) references outlets (business_id, id),
    -- One bucket per full UTC hour, whatever the session time zone is.
    constraint insights_daily_tally_whole_hour
        check (hour_start = date_trunc('hour', hour_start at time zone 'UTC') at time zone 'UTC')
);

alter table insights_daily_tally enable row level security;
alter table insights_daily_tally force row level security;
create policy tenant_isolation on insights_daily_tally
    using (business_id = app_business_id())
    with check (business_id = app_business_id());

-- Module fnb.kitchen (MOD-02 Layar dapur dan printer dapur): stations, the categories each one
-- serves, and the tickets made from orders. Spec: docs/specs/modules/fnb-kitchen.md.
-- The module owns these four tables (module-system.md section 3.1: prefix, business_id, RLS).
-- Orders stay untouched (ADR-0007): a ticket copies the lines it shows, it never edits them.
-- Ticket status is kitchen workflow, not money: it is updated in place, tickets are never deleted.
-- Not mirrored in docs/architecture/schema.sql, like 0003 to 0010.

create table fnb_kitchen_stations (
    id             uuid primary key,
    business_id    uuid        not null references businesses (id),
    name           text        not null check (length(btrim(name)) between 1 and 40),
    printer_name   text        check (printer_name is null or length(printer_name) <= 60),
    auto_print     boolean     not null default false,
    late_after_min int         not null default 15 check (late_after_min between 1 and 240),
    is_default     boolean     not null default false,
    sort           int         not null default 0,
    archived_at    timestamptz,
    created_at     timestamptz not null default now(),
    updated_at     timestamptz not null default now(),
    unique (business_id, id)
);
create unique index fnb_kitchen_stations_name on fnb_kitchen_stations (business_id, lower(name)) where archived_at is null;
create unique index fnb_kitchen_stations_default on fnb_kitchen_stations (business_id) where is_default and archived_at is null;

-- A category goes to at most one station; a category with no row goes to the default station.
create table fnb_kitchen_station_categories (
    business_id uuid not null references businesses (id),
    station_id  uuid not null,
    category_id uuid not null,
    primary key (business_id, category_id),
    foreign key (business_id, station_id) references fnb_kitchen_stations (business_id, id),
    foreign key (business_id, category_id) references categories (business_id, id)
);
create index fnb_kitchen_station_categories_station on fnb_kitchen_station_categories (business_id, station_id);

create table fnb_kitchen_tickets (
    id           uuid primary key,
    business_id  uuid        not null references businesses (id),
    outlet_id    uuid        not null,
    station_id   uuid        not null,
    order_id     uuid        not null,
    order_number text        not null,
    label        text,
    order_type   text,
    status       text        not null default 'new' check (status in ('new', 'ready', 'done', 'cancelled')),
    resend       boolean     not null default false,
    created_at   timestamptz not null,
    ready_at     timestamptz,
    done_at      timestamptz,
    updated_at   timestamptz not null default now(),
    unique (business_id, id),
    foreign key (business_id, outlet_id) references outlets (business_id, id),
    foreign key (business_id, station_id) references fnb_kitchen_stations (business_id, id),
    foreign key (business_id, order_id) references orders (business_id, id)
);
create index fnb_kitchen_tickets_open on fnb_kitchen_tickets (business_id, outlet_id, status, created_at);
create index fnb_kitchen_tickets_order on fnb_kitchen_tickets (business_id, order_id);

create table fnb_kitchen_ticket_lines (
    id            uuid primary key,
    business_id   uuid          not null references businesses (id),
    ticket_id     uuid          not null,
    order_line_id uuid          not null,
    name          text          not null,
    qty           numeric(12, 3) not null check (qty > 0),
    note          text,
    options       text,
    resend        boolean       not null default false,
    unique (business_id, id),
    foreign key (business_id, ticket_id) references fnb_kitchen_tickets (business_id, id),
    foreign key (business_id, order_line_id) references order_lines (business_id, id)
);
create index fnb_kitchen_ticket_lines_ticket on fnb_kitchen_ticket_lines (business_id, ticket_id);
-- One order line is in one ticket. A resend is a second copy on purpose.
create unique index fnb_kitchen_ticket_lines_once on fnb_kitchen_ticket_lines (business_id, order_line_id) where not resend;

alter table fnb_kitchen_stations enable row level security;
alter table fnb_kitchen_stations force row level security;
create policy tenant_isolation on fnb_kitchen_stations
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table fnb_kitchen_station_categories enable row level security;
alter table fnb_kitchen_station_categories force row level security;
create policy tenant_isolation on fnb_kitchen_station_categories
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table fnb_kitchen_tickets enable row level security;
alter table fnb_kitchen_tickets force row level security;
create policy tenant_isolation on fnb_kitchen_tickets
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table fnb_kitchen_ticket_lines enable row level security;
alter table fnb_kitchen_ticket_lines force row level security;
create policy tenant_isolation on fnb_kitchen_ticket_lines
    using (business_id = app_business_id()) with check (business_id = app_business_id());

-- Devices pull tickets and stations through change_log (offline-sync.md section 4); a trigger tells
-- them so no writer can forget. A ticket that leaves new/ready is an archive: the reader serves only
-- live tickets, so "done" and "cancelled" disappear from the kitchen screen.
create or replace function fnb_kitchen_ticket_change_log() returns trigger
    language plpgsql
    as $$
begin
    insert into change_log (business_id, outlet_id, entity, entity_id, op)
    values (new.business_id, new.outlet_id, 'fnb_kitchen_ticket', new.id,
            case when new.status in ('new', 'ready') then 'upsert' else 'archive' end);
    return null;
end
$$;
create trigger fnb_kitchen_tickets_change_log after insert or update on fnb_kitchen_tickets
    for each row execute function fnb_kitchen_ticket_change_log();

create or replace function fnb_kitchen_station_change_log() returns trigger
    language plpgsql
    as $$
begin
    insert into change_log (business_id, outlet_id, entity, entity_id, op)
    values (new.business_id, null, 'fnb_kitchen_station', new.id,
            case when new.archived_at is null then 'upsert' else 'archive' end);
    return null;
end
$$;
create trigger fnb_kitchen_stations_change_log after insert or update on fnb_kitchen_stations
    for each row execute function fnb_kitchen_station_change_log();

-- The category map is part of the station entity: a change of the map re-sends the station.
create or replace function fnb_kitchen_map_change_log() returns trigger
    language plpgsql
    as $$
declare
    sid uuid;
    bid uuid;
begin
    if tg_op = 'DELETE' then
        sid := old.station_id;
        bid := old.business_id;
    else
        sid := new.station_id;
        bid := new.business_id;
    end if;
    insert into change_log (business_id, outlet_id, entity, entity_id, op)
    select bid, null, 'fnb_kitchen_station', s.id, 'upsert'
    from fnb_kitchen_stations s
    where s.business_id = bid and s.archived_at is null
      and (s.id = sid or (tg_op = 'UPDATE' and s.id = old.station_id));
    return null;
end
$$;
create trigger fnb_kitchen_station_categories_change_log after insert or update or delete on fnb_kitchen_station_categories
    for each row execute function fnb_kitchen_map_change_log();

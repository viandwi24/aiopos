-- Open bills (CORE-14, US-070, US-071), split bill (CORE-15, US-072) and the live stream to devices
-- (US-144). Design: docs/specs/sales.md (CORE-14, CORE-15, "Tagihan terbuka lewat sinkron") and
-- docs/architecture/offline-sync.md sections 4 and 5.1. Expand only.
-- Not mirrored in docs/architecture/schema.sql (which stays equal to 0001 + 0002), like 0003 to 0014.

-- 1. An open bill is an order with status 'open' whose lines change by line-level operations from
--    any device of the outlet. Concurrent changes of the same field are decided by the device time
--    of the change, last one wins (offline-sync.md 5.1), so each field keeps when it was set.
alter table orders add column if not exists label_at timestamptz;
alter table order_lines add column if not exists qty_at timestamptz;
alter table order_lines add column if not exists note_at timestamptz;

-- 2. A child of a per-item split carries its share of the difference between the parent's total and
--    the sum of the children computed one by one (money.SplitItems). Paying the child recomputes
--    its total with it. 0 for every other order.
alter table orders add column if not exists rounding_adjust bigint not null default 0;

-- 3. A parent split per item is closed as 'split': its children are the sales, so reports that
--    count 'paid' orders never count the parent too (CORE-15 criterion 2). Widening the list of
--    statuses is an expand.
alter table orders drop constraint if exists orders_status_check;
alter table orders add constraint orders_status_check
    check (status in ('open', 'paid', 'partially_refunded', 'refunded', 'voided', 'split'));
create index if not exists orders_parent on orders (business_id, parent_order_id) where parent_order_id is not null;

-- 4. Every change to a line of an open bill, applied or not: the trail of who added, changed or
--    voided what, on which device. Only appended (ADR-0007): an open bill's lines change in place,
--    this is where the history stays.
create table order_line_changes (
    id              uuid not null,
    business_id     uuid not null references businesses (id),
    order_id        uuid not null,
    order_line_id   uuid not null,
    kind            text not null check (kind in ('add', 'qty', 'note', 'void', 'move')),
    qty_before      numeric(12, 3),
    qty_after       numeric(12, 3),
    note            text,
    reason          text,
    -- applied; stale (an older change than the one stored, last one wins); ignored (the line or
    -- the order was closed or voided before the change arrived)
    outcome         text not null check (outcome in ('applied', 'stale', 'ignored')),
    actor_id        uuid not null,
    approved_by     uuid,
    approval_id     uuid,
    device_id       uuid not null,
    mutation_id     uuid not null,
    created_at      timestamptz not null,
    recorded_at     timestamptz not null default now(),
    primary key (business_id, id),
    foreign key (business_id, order_id) references orders (business_id, id),
    foreign key (business_id, order_line_id) references order_lines (business_id, id)
);
create index order_line_changes_order on order_line_changes (business_id, order_id, recorded_at);

alter table order_line_changes enable row level security;
alter table order_line_changes force row level security;
create policy tenant_isolation on order_line_changes
    using (business_id = app_business_id())
    with check (business_id = app_business_id());
create trigger order_line_changes_append_only before update or delete on order_line_changes
    for each row execute function forbid_change();

-- 5. "Sedang dibuka di K2" (CORE-14 rule 5): an online, soft hold of an open bill by one device. It
--    expires two minutes after the holder's last activity (the device renews it). Not a transaction:
--    a released hold is removed.
create table open_order_claims (
    business_id     uuid not null references businesses (id),
    order_id        uuid not null,
    outlet_id       uuid not null,
    device_id       uuid not null,
    claimed_at      timestamptz not null default now(),
    expires_at      timestamptz not null,
    primary key (business_id, order_id),
    foreign key (business_id, order_id) references orders (business_id, id),
    foreign key (business_id, outlet_id) references outlets (business_id, id),
    foreign key (business_id, device_id) references devices (business_id, id),
    check (expires_at > claimed_at)
);

alter table open_order_claims enable row level security;
alter table open_order_claims force row level security;
create policy tenant_isolation on open_order_claims
    using (business_id = app_business_id())
    with check (business_id = app_business_id());

-- 6. Devices of the outlet keep the open bills in sync through pull (entity open_order, outlet
--    scoped). Whoever changes an open bill (save, line changes, payment, split, void by core/sales,
--    or anything later) must tell them; a trigger does it so no writer can forget: an open order
--    that is inserted or changed logs an upsert, one that leaves 'open' logs an archive.
create or replace function orders_open_change_log() returns trigger
    language plpgsql
    as $$
begin
    if (tg_op = 'INSERT' and new.status = 'open')
       or (tg_op = 'UPDATE' and (old.status = 'open' or new.status = 'open') and old is distinct from new) then
        insert into change_log (business_id, outlet_id, entity, entity_id, op)
        values (new.business_id, new.outlet_id, 'open_order', new.id,
                case when new.status = 'open' then 'upsert' else 'archive' end);
    end if;
    return null;
end
$$;
create trigger orders_open_change_log after insert or update on orders
    for each row execute function orders_open_change_log();

-- 7. Live stream (GET /v1/stream). Every change_log row tells the devices of its business (and
--    outlet) to pull. pg_notify is delivered only when the transaction commits, so a device never
--    pulls before the data is there; identical notifications of one transaction are delivered once,
--    so a bulk import signals once per entity name, not once per row. The payload carries no data,
--    only where to look: the device always reads through pull (offline-sync.md section 4).
create or replace function change_log_notify() returns trigger
    language plpgsql
    as $$
begin
    perform pg_notify('pos_stream', json_build_object(
        't', 'change', 'b', new.business_id, 'o', new.outlet_id,
        'd', json_build_object('entity', new.entity))::text);
    return null;
end
$$;
create trigger change_log_notify after insert on change_log
    for each row execute function change_log_notify();

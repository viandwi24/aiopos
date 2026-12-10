-- Module foundation: outbox dispatch, per-subscriber delivery, ext shape.
-- Design: docs/architecture/events.md section 2, docs/architecture/module-system.md section 3.
-- Not mirrored in docs/architecture/schema.sql (which stays equal to 0001 + 0002), like 0003 and 0004.

-- ---------------------------------------------------------------------
-- Outbox: safe ordering
-- ---------------------------------------------------------------------
-- tx_id is the id of the transaction that wrote the event. The dispatcher only takes events whose
-- tx_id is below the oldest transaction still open (pg_snapshot_xmin), so a slow transaction that
-- commits late can never slip an event in behind one that was already delivered. recorded_at alone
-- cannot promise that: now() is the start of the transaction, not its commit.
alter table outbox_events
    add column tx_id xid8 not null default pg_current_xact_id(),
    add constraint outbox_events_business_id_id_key unique (business_id, id);

create index outbox_dispatch on outbox_events (tx_id, recorded_at, id) where published_at is null;

-- The dispatcher must find which businesses have pending events before it knows any business.
-- Like the lookups of 0004 this is a SELECT-only policy behind a transaction-local setting that
-- only tenant.ScanTx sets, and only for rows not yet published. Writes stay tenant-scoped.
create policy outbox_scan on outbox_events for select
    using (published_at is null and current_setting('app.scan_outbox', true) = 'on');

-- ---------------------------------------------------------------------
-- Delivery: one row per (event, subscriber)
-- ---------------------------------------------------------------------
-- A subscriber's effect and its 'done' row commit in the same transaction, so a resent event
-- cannot run the effect twice (at-least-once delivery, idempotent subscriber). A failure is
-- recorded in its own transaction: it never touches the core transaction that wrote the event.
create table event_deliveries (
    business_id     uuid not null references businesses (id),
    event_id        uuid not null,
    subscriber      text not null,
    status          text not null check (status in ('done', 'failed', 'dead')),
    attempts        smallint not null default 0,
    last_error      text,
    next_attempt_at timestamptz,
    updated_at      timestamptz not null default now(),
    primary key (business_id, event_id, subscriber),
    foreign key (business_id, event_id) references outbox_events (business_id, id)
);
create index event_deliveries_retry on event_deliveries (business_id, next_attempt_at) where status = 'failed';

alter table event_deliveries enable row level security;
alter table event_deliveries force row level security;
create policy tenant_isolation on event_deliveries
    using (business_id = app_business_id())
    with check (business_id = app_business_id());

-- ---------------------------------------------------------------------
-- ext is always an object: one key per module (module-system.md section 3.1)
-- ---------------------------------------------------------------------
alter table orders add constraint orders_ext_is_object check (jsonb_typeof(ext) = 'object');
alter table order_lines add constraint order_lines_ext_is_object check (jsonb_typeof(ext) = 'object');
alter table payments add constraint payments_ext_is_object check (jsonb_typeof(ext) = 'object');

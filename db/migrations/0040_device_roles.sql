-- PKG-02 Kiosk, layar pelanggan, layar antrean: extra device roles from the same app.
-- Spec: docs/specs/device-roles.md. Expand only. Not mirrored in docs/architecture/schema.sql, like 0003 to 0039.
--
-- devices.role already allows cashier, customer_display, kiosk, kitchen_display and queue_display (0001); this
-- migration only closes the pairing code, which accepted any text.
-- queue_events: the manual "panggil" of the cashier for the queue screen (used when no kitchen ticket decides). Append
--               only: the latest event of an order is its state, so a correction is a new row (ADR-0007 spirit).
-- fnb_qr_orders: a kiosk order lands in the inbox of the QR orders, so the cashier accepts it with the same tap.
--               It has no table (table_id becomes optional), a source and the kiosk device that sent it.
--               The rule "a QR order has a table, a kiosk order has none" lives in the service: the isolation
--               generator cannot seed a cross-column check.

alter table device_pairing_codes
    add constraint device_pairing_codes_role_check
    check (role in ('cashier', 'customer_display', 'queue_display', 'kiosk'));
-- The exit PIN of a kiosk (argon2id, like staff PINs), set by the owner when the code is made and handed to that one
-- tablet in the pairing answer. The kiosk never receives staff rows (docs/specs/device-roles.md, invariant 7).
alter table device_pairing_codes add column exit_pin_hash text;
alter table device_pairing_codes
    add constraint device_pairing_codes_exit_pin_check check (exit_pin_hash is null or role = 'kiosk');

create table queue_events (
    id          uuid primary key, -- made by the cashier device (UUIDv7), so a resend is one event
    business_id uuid        not null references businesses (id),
    outlet_id   uuid        not null,
    order_id    uuid        not null,
    status      text        not null check (status in ('preparing', 'ready', 'done')),
    actor_id    uuid        not null,
    device_id   uuid        not null,
    created_at  timestamptz not null default now(),
    unique (business_id, id),
    foreign key (business_id, outlet_id) references outlets (business_id, id),
    foreign key (business_id, order_id) references orders (business_id, id),
    foreign key (business_id, actor_id) references memberships (business_id, id),
    foreign key (business_id, device_id) references devices (business_id, id)
);
create index queue_events_order on queue_events (business_id, order_id, created_at desc, id desc);
create index queue_events_outlet on queue_events (business_id, outlet_id, created_at desc);
create trigger queue_events_append_only
    before update or delete on queue_events
    for each row execute function forbid_change();

alter table queue_events enable row level security;
alter table queue_events force row level security;
create policy tenant_isolation on queue_events
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table fnb_qr_orders alter column table_id drop not null;
alter table fnb_qr_orders add column source text not null default 'qr' check (source in ('qr', 'kiosk'));
alter table fnb_qr_orders add column kiosk_device_id uuid;
alter table fnb_qr_orders add column kiosk_label text check (kiosk_label is null or length(kiosk_label) <= 20);
alter table fnb_qr_orders
    add foreign key (business_id, kiosk_device_id) references devices (business_id, id);
create index fnb_qr_orders_kiosk_pending on fnb_qr_orders (business_id, kiosk_device_id, created_at)
    where status = 'pending' and source = 'kiosk';

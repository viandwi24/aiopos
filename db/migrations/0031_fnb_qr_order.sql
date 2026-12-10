-- Module fnb.qr_order (MOD-04 Pesan lewat QR): a guest scans the QR on a table, sees the menu on a
-- public page and sends an order. The order waits here as a request; the cashier accepts it with one
-- tap, and the cashier device then saves it as a normal open bill (order.save_open, same bill list).
-- Rejected or waiting requests never touch orders (ADR-0007: nothing in orders is rewritten).
-- Not mirrored in docs/architecture/schema.sql, like 0003 to 0030.
--
-- fnb_qr_settings: the business-wide "terima pesanan" switch.
-- fnb_qr_tables:   the unguessable token printed in the QR of a table (rotatable in place). The public
--                  page does not know the business, so it finds the row through the read-only lookup
--                  policy qr_token_lookup (app.qr_token, set only by tenant.LookupTx), like
--                  receipt_token_lookup in 0022, then works in a normal tenant transaction.
-- fnb_qr_orders / fnb_qr_order_lines: the requests with prices frozen from the catalog by the server.

create table fnb_qr_settings (
    business_id uuid primary key references businesses (id),
    accepting   boolean     not null default true,
    updated_at  timestamptz not null default now()
);

create table fnb_qr_tables (
    id          uuid primary key,
    business_id uuid        not null references businesses (id),
    table_id    uuid        not null,
    token       text        not null check (length(token) > 0), -- 22 chars base64url of 16 random bytes (checked in code)
    rotated_at  timestamptz not null default now(),
    created_at  timestamptz not null default now(),
    unique (business_id, id),
    unique (business_id, table_id),
    unique (token), -- the lookup comes before the business is known, so the token itself must be unique
    foreign key (business_id, table_id) references fnb_tables (business_id, id)
);

create table fnb_qr_orders (
    id            uuid primary key, -- made by the guest's browser (UUIDv7), so a double tap is one order
    business_id   uuid        not null references businesses (id),
    outlet_id     uuid        not null,
    table_id      uuid        not null,
    status        text        not null default 'pending' check (status in ('pending', 'accepted', 'rejected')),
    customer_name text        check (customer_name is null or length(customer_name) <= 40),
    note          text        check (note is null or length(note) <= 200),
    subtotal      bigint      not null default 0 check (subtotal >= 0),
    order_id      uuid,       -- the open bill made from it, set when accepted
    decided_by    uuid,
    decided_at    timestamptz,
    reject_reason text        check (reject_reason is null or length(reject_reason) <= 200),
    created_at    timestamptz not null default now(),
    unique (business_id, id),
    foreign key (business_id, outlet_id) references outlets (business_id, id),
    foreign key (business_id, table_id) references fnb_tables (business_id, id),
    foreign key (business_id, order_id) references orders (business_id, id),
    foreign key (business_id, decided_by) references memberships (business_id, id)
);
create index fnb_qr_orders_pending on fnb_qr_orders (business_id, outlet_id, created_at) where status = 'pending';
create index fnb_qr_orders_table on fnb_qr_orders (business_id, table_id, created_at) where status = 'pending';

create table fnb_qr_order_lines (
    id             uuid primary key,
    business_id    uuid   not null references businesses (id),
    qr_order_id    uuid   not null,
    line_no        int    not null default 0,
    variant_id     uuid   not null,
    product_id     uuid   not null,
    product_name   text   not null,
    variant_name   text   not null default '',
    category_id    uuid,
    qty            int    not null default 1 check (qty >= 1),
    unit_price     bigint not null check (unit_price >= 0),
    modifiers      jsonb  not null default '[]',
    modifiers_total bigint not null default 0 check (modifiers_total >= 0),
    gross          bigint not null check (gross >= 0),
    tax_exempt     boolean not null default false,
    note           text   check (note is null or length(note) <= 100),
    unique (business_id, id),
    foreign key (business_id, qr_order_id) references fnb_qr_orders (business_id, id),
    foreign key (business_id, variant_id) references product_variants (business_id, id)
);
create index fnb_qr_order_lines_order on fnb_qr_order_lines (business_id, qr_order_id, line_no);

alter table fnb_qr_settings enable row level security;
alter table fnb_qr_settings force row level security;
create policy tenant_isolation on fnb_qr_settings
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table fnb_qr_tables enable row level security;
alter table fnb_qr_tables force row level security;
create policy tenant_isolation on fnb_qr_tables
    using (business_id = app_business_id()) with check (business_id = app_business_id());
-- Read only, one row: the table whose token the server just received from the public page.
create policy qr_token_lookup on fnb_qr_tables for select
    using (token = nullif(current_setting('app.qr_token', true), ''));

alter table fnb_qr_orders enable row level security;
alter table fnb_qr_orders force row level security;
create policy tenant_isolation on fnb_qr_orders
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table fnb_qr_order_lines enable row level security;
alter table fnb_qr_order_lines force row level security;
create policy tenant_isolation on fnb_qr_order_lines
    using (business_id = app_business_id()) with check (business_id = app_business_id());

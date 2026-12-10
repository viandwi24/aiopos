-- PAR-11 QR Order lanjutan (module fnb.qr_order, docs/specs/modules/fnb-qr-order.md). Expand only.
--
-- fnb_qr_settings: token_ttl_hours (null = no expiry; 3, 6, 12 or 24 hours counted from the token's
--   rotated_at), pay_mode ('later' pays at the till, 'now' pays by QRIS on the guest's phone first),
--   category_filter (true = the QR menu shows only the categories listed in fnb_qr_categories).
-- fnb_qr_categories: the categories shown when category_filter is on (a link row, removed when unticked).
-- fnb_qr_sold_out:   products the owner marked "Habis" for the QR menu (a switch row, removed when back).
-- fnb_qr_orders:     pay_mode of the request, the frozen total, the id of the bill the till will make
--   (bill_id, assigned by the server so a guest cannot choose an order id), the quoted service charge, tax
--   and rounding (what the guest saw) and the payment intent of a
--   pay-now request. payment_status: none (pay at the till), awaiting (QRIS asked, not paid yet),
--   paid (the provider captured exactly the total). A pay-now request is shown to the till only once
--   it is paid. No payment row is made here: the till writes the QRIS payment with the existing intent
--   (docs/specs/payments.md), so unused captured money stays an orphan payment.
-- Not mirrored in docs/architecture/schema.sql.

alter table fnb_qr_settings add column token_ttl_hours int check (token_ttl_hours is null or token_ttl_hours in (3, 6, 12, 24));
alter table fnb_qr_settings add column pay_mode text not null default 'later' check (pay_mode in ('later', 'now'));
alter table fnb_qr_settings add column category_filter boolean not null default false;

create table fnb_qr_categories (
    business_id uuid        not null references businesses (id),
    category_id uuid        not null,
    created_at  timestamptz not null default now(),
    primary key (business_id, category_id),
    foreign key (business_id, category_id) references categories (business_id, id)
);

create table fnb_qr_sold_out (
    business_id uuid        not null references businesses (id),
    product_id  uuid        not null,
    marked_by   uuid,
    created_at  timestamptz not null default now(),
    primary key (business_id, product_id),
    foreign key (business_id, product_id) references products (business_id, id),
    foreign key (business_id, marked_by) references memberships (business_id, id)
);

alter table fnb_qr_orders add column pay_mode text not null default 'later' check (pay_mode in ('later', 'now'));
alter table fnb_qr_orders add column payment_status text not null default 'none' check (payment_status in ('none', 'awaiting', 'paid'));
alter table fnb_qr_orders add column total bigint check (total is null or total >= 0);
alter table fnb_qr_orders add column service_charge bigint not null default 0;
alter table fnb_qr_orders add column tax bigint not null default 0;
alter table fnb_qr_orders add column rounding bigint not null default 0;
alter table fnb_qr_orders add column bill_id uuid;
alter table fnb_qr_orders add column intent_id uuid;
alter table fnb_qr_orders add constraint fnb_qr_orders_pay_now check (pay_mode = 'later' or (total is not null and bill_id is not null and intent_id is not null));
create unique index fnb_qr_orders_intent on fnb_qr_orders (business_id, intent_id) where intent_id is not null;

alter table fnb_qr_categories enable row level security;
alter table fnb_qr_categories force row level security;
create policy tenant_isolation on fnb_qr_categories
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table fnb_qr_sold_out enable row level security;
alter table fnb_qr_sold_out force row level security;
create policy tenant_isolation on fnb_qr_sold_out
    using (business_id = app_business_id()) with check (business_id = app_business_id());

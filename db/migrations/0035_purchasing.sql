-- 0035: module inventory.purchasing (MOD-07, docs/specs/modules/inventory-purchasing.md). Expand only.
-- Not mirrored in docs/architecture/schema.sql, like 0003 to 0034.
--
-- Suppliers, purchase orders, goods receipts, supplier bills (hutang) and supplier payments.
-- Stock itself is not touched here: a receipt writes stock IN movements through the stock domain
-- ('purchase' is already an allowed stock_movements.reason since 0001) and, when fnb.recipes is on,
-- ingredient 'receive' movements through the recipes module.
-- Quantities are thousandths of a unit (bigint), money is whole rupiah (bigint). No floats.

create table purchase_suppliers (
    id          uuid primary key,
    business_id uuid        not null references businesses (id),
    name        text        not null check (length(btrim(name)) between 1 and 80),
    contact     text        check (contact is null or length(contact) <= 80),
    phone       text        check (phone is null or length(phone) <= 30),
    address     text        check (address is null or length(address) <= 200),
    note        text        check (note is null or length(note) <= 200),
    -- Days from a receipt to the due date of its bill. 0 means due the same day.
    term_days   integer     not null default 0 check (term_days between 0 and 365),
    archived_at timestamptz,
    created_at  timestamptz not null default now(),
    updated_at  timestamptz not null default now(),
    unique (business_id, id)
);
create unique index purchase_suppliers_name on purchase_suppliers (business_id, lower(name)) where archived_at is null;

-- A purchase order: draft -> ordered -> partial -> received -> closed, or cancelled from draft/ordered
-- while nothing was received. Lines are editable only in draft. The status rules live in the service.
create table purchase_orders (
    id            uuid primary key,
    business_id   uuid        not null references businesses (id),
    number        text        not null check (length(number) between 1 and 30),
    supplier_id   uuid        not null,
    outlet_id     uuid        not null,
    status        text        not null default 'draft'
                  check (status in ('draft', 'ordered', 'partial', 'received', 'closed', 'cancelled')),
    expected_date date,
    note          text        check (note is null or length(note) <= 200),
    -- Sum of qty x unit_cost of the lines, kept in step with them while the order is a draft.
    total         bigint      not null default 0 check (total >= 0),
    created_by    uuid,
    created_at    timestamptz not null default now(),
    updated_at    timestamptz not null default now(),
    ordered_at    timestamptz,
    closed_at     timestamptz,
    cancelled_at  timestamptz,
    unique (business_id, id),
    unique (business_id, number),
    foreign key (business_id, supplier_id) references purchase_suppliers (business_id, id),
    foreign key (business_id, outlet_id) references outlets (business_id, id),
    foreign key (business_id, created_by) references memberships (business_id, id)
);
create index purchase_orders_list on purchase_orders (business_id, status, created_at desc);
create index purchase_orders_supplier on purchase_orders (business_id, supplier_id);

-- item_kind 'variant': item_id is a product_variants id (stock of the order's outlet).
-- item_kind 'ingredient': item_id is a fnb_ingredients id (module fnb.recipes, whole units only).
-- item_id has no foreign key because it points at one of two tables; the service checks it.
-- name and unit are a snapshot, so the order reads the same after the item is renamed.
create table purchase_order_lines (
    id          uuid primary key,
    business_id uuid           not null references businesses (id),
    order_id    uuid           not null,
    position    integer        not null default 0,
    item_kind   text           not null check (item_kind in ('variant', 'ingredient')),
    item_id     uuid           not null,
    name        text           not null check (length(name) between 1 and 200),
    unit        text           not null default '' check (length(unit) <= 10),
    qty         bigint         not null check (qty > 0),
    received    bigint         not null default 0 check (received >= 0),
    unit_cost   bigint         not null default 0 check (unit_cost >= 0),
    unique (business_id, id),
    foreign key (business_id, order_id) references purchase_orders (business_id, id)
);
create index purchase_order_lines_order on purchase_order_lines (business_id, order_id, position);

-- A goods receipt: what arrived on one day for one order. The id is the client's (UUIDv7), so a
-- resent request writes nothing twice. A receipt is a record: never changed, never deleted.
create table purchase_receipts (
    id          uuid primary key,
    business_id uuid        not null references businesses (id),
    number      text        not null check (length(number) between 1 and 30),
    order_id    uuid        not null,
    supplier_id uuid        not null,
    outlet_id   uuid        not null,
    total       bigint      not null default 0 check (total >= 0),
    cost_updated boolean    not null default false,
    note        text        check (note is null or length(note) <= 200),
    received_by uuid,
    received_at timestamptz not null default now(),
    unique (business_id, id),
    unique (business_id, number),
    foreign key (business_id, order_id) references purchase_orders (business_id, id),
    foreign key (business_id, supplier_id) references purchase_suppliers (business_id, id),
    foreign key (business_id, outlet_id) references outlets (business_id, id),
    foreign key (business_id, received_by) references memberships (business_id, id)
);
create index purchase_receipts_order on purchase_receipts (business_id, order_id, received_at);

-- The id of a receipt line is the source of its stock movement (stock_movements.ref_line_id), which
-- makes the stock side idempotent per receipt line.
create table purchase_receipt_lines (
    id            uuid primary key,
    business_id   uuid   not null references businesses (id),
    receipt_id    uuid   not null,
    order_line_id uuid   not null,
    item_kind     text   not null check (item_kind in ('variant', 'ingredient')),
    item_id       uuid   not null,
    name          text   not null check (length(name) between 1 and 200),
    qty           bigint not null check (qty > 0),
    unit_cost     bigint not null default 0 check (unit_cost >= 0),
    line_total    bigint not null default 0 check (line_total >= 0),
    unique (business_id, id),
    unique (business_id, receipt_id, order_line_id),
    foreign key (business_id, receipt_id) references purchase_receipts (business_id, id),
    foreign key (business_id, order_line_id) references purchase_order_lines (business_id, id)
);

-- Hutang supplier: one bill per receipt that cost something. paid is the running sum of
-- supplier_payments, written in the same transaction as each payment (like stock balances).
create table supplier_bills (
    id          uuid primary key,
    business_id uuid        not null references businesses (id),
    supplier_id uuid        not null,
    receipt_id  uuid        not null,
    number      text        not null check (length(number) between 1 and 30),
    amount      bigint      not null check (amount > 0),
    paid        bigint      not null default 0 check (paid >= 0 and paid <= amount),
    due_date    date        not null,
    created_at  timestamptz not null default now(),
    unique (business_id, id),
    unique (business_id, receipt_id),
    foreign key (business_id, supplier_id) references purchase_suppliers (business_id, id),
    foreign key (business_id, receipt_id) references purchase_receipts (business_id, id)
);
create index supplier_bills_due on supplier_bills (business_id, due_date) where paid < amount;
create index supplier_bills_supplier on supplier_bills (business_id, supplier_id);

-- Payments to a supplier. Append-only: a mistake is not edited away (ADR-0007).
create table supplier_payments (
    id          uuid primary key,
    business_id uuid        not null references businesses (id),
    bill_id     uuid        not null,
    supplier_id uuid        not null,
    amount      bigint      not null check (amount > 0),
    method      text        not null check (method in ('cash', 'transfer')),
    paid_at     timestamptz not null,
    note        text        check (note is null or length(note) <= 200),
    created_by  uuid,
    created_at  timestamptz not null default now(),
    unique (business_id, id),
    foreign key (business_id, bill_id) references supplier_bills (business_id, id),
    foreign key (business_id, supplier_id) references purchase_suppliers (business_id, id),
    foreign key (business_id, created_by) references memberships (business_id, id)
);
create index supplier_payments_bill on supplier_payments (business_id, bill_id, paid_at);

-- Records are never deleted; receipts and payments are never changed either.
create trigger purchase_orders_no_delete before delete on purchase_orders
    for each row execute function forbid_change();
create trigger purchase_suppliers_no_delete before delete on purchase_suppliers
    for each row execute function forbid_change();
create trigger purchase_receipts_append_only before update or delete on purchase_receipts
    for each row execute function forbid_change();
create trigger purchase_receipt_lines_append_only before update or delete on purchase_receipt_lines
    for each row execute function forbid_change();
create trigger supplier_bills_no_delete before delete on supplier_bills
    for each row execute function forbid_change();
create trigger supplier_payments_append_only before update or delete on supplier_payments
    for each row execute function forbid_change();

-- A purchase receipt may add to an ingredient: widen the ref_type list of the recipes ledger (0029).
-- Widening an in-list check replaces the old constraint by a superset.
alter table fnb_ingredient_movements drop constraint if exists fnb_ingredient_movements_ref_type_check;
alter table fnb_ingredient_movements add constraint fnb_ingredient_movements_ref_type_check
    check (ref_type in ('order', 'refund', 'purchase_receipt')) not valid;
alter table fnb_ingredient_movements validate constraint fnb_ingredient_movements_ref_type_check;

alter table purchase_suppliers enable row level security;
alter table purchase_suppliers force row level security;
create policy tenant_isolation on purchase_suppliers
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table purchase_orders enable row level security;
alter table purchase_orders force row level security;
create policy tenant_isolation on purchase_orders
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table purchase_order_lines enable row level security;
alter table purchase_order_lines force row level security;
create policy tenant_isolation on purchase_order_lines
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table purchase_receipts enable row level security;
alter table purchase_receipts force row level security;
create policy tenant_isolation on purchase_receipts
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table purchase_receipt_lines enable row level security;
alter table purchase_receipt_lines force row level security;
create policy tenant_isolation on purchase_receipt_lines
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table supplier_bills enable row level security;
alter table supplier_bills force row level security;
create policy tenant_isolation on supplier_bills
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table supplier_payments enable row level security;
alter table supplier_payments force row level security;
create policy tenant_isolation on supplier_payments
    using (business_id = app_business_id()) with check (business_id = app_business_id());

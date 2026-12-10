-- 0051 (PAR-13): module inventory.purchasing, advanced purchasing. Expand only.
-- Spec: docs/specs/modules/inventory-purchasing.md. Not mirrored in docs/architecture/schema.sql, like 0003 to 0050.
--
-- Returns to a supplier (purchase_returns: draft, sent; a sent return writes a negative stock movement per line and
-- settles itself against the supplier's debt or becomes a credit note), supplier credit notes (supplier_credits, used
-- against later bills), the cost method of the business (last purchase price or moving average) and the running
-- average cost per variant. Nothing is deleted or edited in place (ADR-0007): a credit note is spent through
-- append-only rows, and the paid total of a bill grows like it does for a payment.

-- 1. One new stock ledger reason. Widening an in-list check, replaced by a superset (the pattern of 0024, 0039, 0047).
alter table stock_movements drop constraint if exists stock_movements_reason_check;
alter table stock_movements add constraint stock_movements_reason_check check (reason in
    ('sale', 'refund', 'void', 'adjustment_in', 'adjustment_out', 'opname',
     'purchase', 'transfer_in', 'transfer_out', 'initial', 'opname_late_sync',
     'marketplace_sale', 'marketplace_return', 'unit_sale', 'unit_return',
     'purchase_return')) not valid;
alter table stock_movements validate constraint stock_movements_reason_check;

-- 2. A credit note spent against a bill is a payment of method 'credit' (it grows supplier_bills.paid in the same
-- transaction). It is not cash: the module does not announce it as supplier_payment.created.
alter table supplier_payments drop constraint if exists supplier_payments_method_check;
alter table supplier_payments add constraint supplier_payments_method_check
    check (method in ('cash', 'transfer', 'credit')) not valid;
alter table supplier_payments validate constraint supplier_payments_method_check;

-- 3. The cost method of the business: 'last' (the cost follows the last purchase price when a receipt asks for it,
-- the behaviour before this migration) or 'average' (moving average, decision Q19; FIFO and LIFO are not built).
-- No row = 'last'. Changing the method rewrites no history.
create table purchasing_settings (
    business_id uuid        primary key references businesses (id),
    cost_method text        not null default 'last' check (cost_method in ('last', 'average')),
    updated_by  uuid,
    updated_at  timestamptz not null default now(),
    foreign key (business_id, updated_by) references memberships (business_id, id)
);

-- 4. The running average cost of a variant, in whole rupiah (half up), written when goods are received under the
-- 'average' method. qty_milli is the quantity the average stood on right after that receipt (all outlets).
create table purchasing_variant_costs (
    business_id  uuid        not null references businesses (id),
    variant_id   uuid        not null,
    average_cost bigint      not null check (average_cost >= 0),
    last_cost    bigint      not null check (last_cost >= 0),
    qty_milli    bigint      not null check (qty_milli >= 0),
    receipt_id   uuid,
    updated_at   timestamptz not null default now(),
    primary key (business_id, variant_id),
    foreign key (business_id, variant_id) references product_variants (business_id, id)
);

-- 5. A return to a supplier: draft -> sent, or cancelled from draft. Lines are editable only in draft (service).
-- settlement says how a sent return is settled: 'bill' takes it off the open bills of the supplier (oldest due
-- first; what is left over becomes a credit note), 'credit' keeps all of it as a credit note.
create table purchase_returns (
    id           uuid primary key,
    business_id  uuid        not null references businesses (id),
    number       text        not null check (length(number) between 1 and 30),
    supplier_id  uuid        not null,
    outlet_id    uuid        not null,
    status       text        not null default 'draft' check (status in ('draft', 'sent', 'cancelled')),
    settlement   text        check (settlement in ('bill', 'credit')),
    note         text        check (note is null or length(note) <= 200),
    -- Sum of qty x unit_cost of the lines, kept in step with them while the return is a draft.
    total        bigint      not null default 0 check (total >= 0),
    created_by   uuid,
    created_at   timestamptz not null default now(),
    updated_at   timestamptz not null default now(),
    sent_at      timestamptz,
    cancelled_at timestamptz,
    unique (business_id, id),
    unique (business_id, number),
    check (status <> 'sent' or (settlement is not null and sent_at is not null)),
    foreign key (business_id, supplier_id) references purchase_suppliers (business_id, id),
    foreign key (business_id, outlet_id) references outlets (business_id, id),
    foreign key (business_id, created_by) references memberships (business_id, id)
);
create index purchase_returns_list on purchase_returns (business_id, status, created_at desc);
create index purchase_returns_supplier on purchase_returns (business_id, supplier_id);

-- name and unit are a snapshot, so the return reads the same after the item is renamed. The id of a line is the
-- source of its stock movement (stock_movements.ref_line_id).
create table purchase_return_lines (
    id          uuid primary key,
    business_id uuid    not null references businesses (id),
    return_id   uuid    not null,
    position    integer not null default 0,
    variant_id  uuid    not null,
    name        text    not null check (length(name) between 1 and 200),
    qty         bigint  not null check (qty > 0),
    unit_cost   bigint  not null default 0 check (unit_cost >= 0),
    line_total  bigint  not null default 0 check (line_total >= 0),
    unique (business_id, id),
    foreign key (business_id, return_id) references purchase_returns (business_id, id),
    foreign key (business_id, variant_id) references product_variants (business_id, id)
);
create index purchase_return_lines_return on purchase_return_lines (business_id, return_id, position);

-- 6. A credit note from a supplier: one per sent return that is worth money. used is the running sum of
-- supplier_credit_uses, written in the same transaction as each use (like supplier_bills.paid).
create table supplier_credits (
    id          uuid primary key,
    business_id uuid        not null references businesses (id),
    supplier_id uuid        not null,
    return_id   uuid        not null,
    number      text        not null check (length(number) between 1 and 30),
    amount      bigint      not null check (amount > 0),
    used        bigint      not null default 0 check (used >= 0 and used <= amount),
    created_at  timestamptz not null default now(),
    unique (business_id, id),
    unique (business_id, return_id),
    foreign key (business_id, supplier_id) references purchase_suppliers (business_id, id),
    foreign key (business_id, return_id) references purchase_returns (business_id, id)
);
create index supplier_credits_open on supplier_credits (business_id, supplier_id) where used < amount;

-- Spending a credit note on a bill. Append-only; payment_id is the 'credit' payment it made.
create table supplier_credit_uses (
    id          uuid primary key,
    business_id uuid        not null references businesses (id),
    credit_id   uuid        not null,
    bill_id     uuid        not null,
    payment_id  uuid        not null,
    amount      bigint      not null check (amount > 0),
    created_by  uuid,
    created_at  timestamptz not null default now(),
    unique (business_id, id),
    unique (business_id, payment_id),
    foreign key (business_id, credit_id) references supplier_credits (business_id, id),
    foreign key (business_id, bill_id) references supplier_bills (business_id, id),
    foreign key (business_id, payment_id) references supplier_payments (business_id, id),
    foreign key (business_id, created_by) references memberships (business_id, id)
);
create index supplier_credit_uses_credit on supplier_credit_uses (business_id, credit_id);

-- Records are never deleted; credit uses are never changed either.
create trigger purchase_returns_no_delete before delete on purchase_returns
    for each row execute function forbid_change();
create trigger supplier_credits_no_delete before delete on supplier_credits
    for each row execute function forbid_change();
create trigger supplier_credit_uses_append_only before update or delete on supplier_credit_uses
    for each row execute function forbid_change();

alter table purchasing_settings enable row level security;
alter table purchasing_settings force row level security;
create policy tenant_isolation on purchasing_settings
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table purchasing_variant_costs enable row level security;
alter table purchasing_variant_costs force row level security;
create policy tenant_isolation on purchasing_variant_costs
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table purchase_returns enable row level security;
alter table purchase_returns force row level security;
create policy tenant_isolation on purchase_returns
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table purchase_return_lines enable row level security;
alter table purchase_return_lines force row level security;
create policy tenant_isolation on purchase_return_lines
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table supplier_credits enable row level security;
alter table supplier_credits force row level security;
create policy tenant_isolation on supplier_credits
    using (business_id = app_business_id()) with check (business_id = app_business_id());

alter table supplier_credit_uses enable row level security;
alter table supplier_credit_uses force row level security;
create policy tenant_isolation on supplier_credit_uses
    using (business_id = app_business_id()) with check (business_id = app_business_id());

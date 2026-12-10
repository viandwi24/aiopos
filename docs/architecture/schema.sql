-- =====================================================================
-- Draf skema PostgreSQL untuk MVP
-- Status: rancangan pra-sprint, 6 Desember 2026.
-- Berkas ini menjadi migrasi awal di db/migrations pada Sprint 0.
-- Versi target: PostgreSQL 18. Diuji di 16; uji ulang di 18 pada Sprint 0.
-- Aturan: lihat docs/architecture/data-model.md dan docs/architecture/multitenancy.md.
--
-- Konvensi
--   * ID uuid dibuat aplikasi (UUIDv7); tidak ada default di DB.
--   * Uang: bigint rupiah. Persen: integer basis poin.
--   * Setiap tabel usaha: kolom business_id, unique (business_id, id),
--     kunci asing komposit, dan kebijakan RLS (bagian paling bawah).
-- =====================================================================

create extension if not exists citext;

-- ---------------------------------------------------------------------
-- Identitas global (tanpa RLS; hanya diakses modul auth)
-- ---------------------------------------------------------------------

create table users (
    id              uuid primary key,
    email           citext unique,
    phone           text unique,
    phone_verified_at timestamptz,
    password_hash   text not null,
    full_name       text not null,
    created_at      timestamptz not null default now(),
    disabled_at     timestamptz,
    constraint users_contact_required check (email is not null or phone is not null)
);

-- ---------------------------------------------------------------------
-- Tenant
-- ---------------------------------------------------------------------

create table businesses (
    id              uuid primary key,
    name            text not null,
    business_type   text not null check (business_type in ('fnb', 'retail', 'service', 'other')),
    timezone        text not null default 'Asia/Jakarta',
    currency        char(3) not null default 'IDR',
    plan            text not null default 'free' check (plan in ('free', 'grow')),
    created_by      uuid not null references users (id),
    created_at      timestamptz not null default now(),
    deleted_at      timestamptz
);

create table business_settings (
    business_id             uuid primary key references businesses (id),
    tax_rate_bp             integer not null default 0 check (tax_rate_bp between 0 and 10000),
    tax_inclusive           boolean not null default false,
    tax_includes_service    boolean not null default false,
    service_charge_bp       integer not null default 0 check (service_charge_bp between 0 and 10000),
    service_order_types     text[] not null default '{dine_in}',
    rounding_mode           text not null default 'none' check (rounding_mode in ('none', 'down', 'up', 'nearest')),
    rounding_unit           integer not null default 100 check (rounding_unit in (1, 100, 500, 1000)),
    require_shift           boolean not null default true,
    blind_close             boolean not null default true,
    cash_variance_note_threshold bigint not null default 10000,
    auto_lock_minutes       integer not null default 10 check (auto_lock_minutes between 1 and 240),
    receipt_show_logo       boolean not null default true,
    receipt_show_address    boolean not null default true,
    receipt_show_cashier    boolean not null default true,
    receipt_show_qr         boolean not null default true,
    receipt_footer          text not null default 'Terima kasih',
    receipt_auto_print      boolean not null default true,
    order_types_enabled     boolean not null default true,
    preset                  text not null default 'other',
    updated_at              timestamptz not null default now()
);

create table outlets (
    id              uuid primary key,
    business_id     uuid not null references businesses (id),
    code            text not null check (code ~ '^[A-Z]{2,5}$'),
    name            text not null,
    address         text,
    phone           text,
    created_at      timestamptz not null default now(),
    archived_at     timestamptz,
    unique (business_id, id),
    unique (business_id, code)
);

create table memberships (
    id              uuid primary key,
    business_id     uuid not null references businesses (id),
    user_id         uuid references users (id),
    display_name    text not null,
    role            text not null check (role in ('owner', 'manager', 'supervisor', 'cashier')),
    pin_hash        text,
    pin_length      smallint check (pin_length between 4 and 6),
    pin_updated_at  timestamptz,
    permissions_add    text[] not null default '{}',
    permissions_remove text[] not null default '{}',
    discount_limit_bp  integer not null default 0 check (discount_limit_bp between 0 and 10000),
    all_outlets     boolean not null default true,
    status          text not null default 'active' check (status in ('active', 'disabled')),
    created_at      timestamptz not null default now(),
    unique (business_id, id),
    unique (business_id, user_id)
);

create table membership_outlets (
    business_id     uuid not null,
    membership_id   uuid not null,
    outlet_id       uuid not null,
    primary key (membership_id, outlet_id),
    foreign key (business_id, membership_id) references memberships (business_id, id),
    foreign key (business_id, outlet_id) references outlets (business_id, id)
);

create table devices (
    id              uuid primary key,
    business_id     uuid not null,
    outlet_id       uuid not null,
    code            text not null check (code ~ '^K[0-9]{1,3}$'),
    name            text not null,
    role            text not null default 'cashier'
                    check (role in ('cashier', 'customer_display', 'kiosk', 'kitchen_display', 'queue_display')),
    platform        text not null check (platform in ('android', 'ios_web', 'desktop_web', 'web')),
    app_version     text,
    token_hash      text not null,
    paired_by       uuid not null,
    paired_at       timestamptz not null default now(),
    last_seen_at    timestamptz,
    pending_mutations integer not null default 0,
    revoked_at      timestamptz,
    unique (business_id, id),
    unique (outlet_id, code),
    foreign key (business_id, outlet_id) references outlets (business_id, id),
    foreign key (business_id, paired_by) references memberships (business_id, id)
);

-- Dicari dengan hash kode sebelum perangkat tahu usahanya: tanpa RLS,
-- diakses lewat fungsi SECURITY DEFINER (lihat multitenancy.md bagian 3).
create table device_pairing_codes (
    code_hash       text primary key,
    business_id     uuid not null references businesses (id),
    outlet_id       uuid not null,
    role            text not null default 'cashier',
    created_by      uuid not null,
    expires_at      timestamptz not null,
    used_at         timestamptz,
    used_by_device  uuid
);

-- ---------------------------------------------------------------------
-- Katalog
-- ---------------------------------------------------------------------

create table categories (
    id              uuid primary key,
    business_id     uuid not null references businesses (id),
    name            text not null,
    sort            integer not null default 0,
    archived_at     timestamptz,
    updated_at      timestamptz not null default now(),
    unique (business_id, id)
);

create table products (
    id              uuid primary key,
    business_id     uuid not null references businesses (id),
    category_id     uuid,
    name            text not null,
    kind            text not null default 'item' check (kind in ('item', 'service')),
    track_stock     boolean not null default true,
    tax_exempt      boolean not null default false,
    image_key       text,
    archived_at     timestamptz,
    updated_at      timestamptz not null default now(),
    unique (business_id, id),
    foreign key (business_id, category_id) references categories (business_id, id)
);

create table product_variants (
    id              uuid primary key,
    business_id     uuid not null,
    product_id      uuid not null,
    name            text not null default '',
    is_default      boolean not null default false,
    sku             text not null,
    barcode         text,
    price           bigint not null check (price >= 0),
    cost            bigint check (cost >= 0),
    min_stock       numeric(12, 3),
    sort            integer not null default 0,
    archived_at     timestamptz,
    updated_at      timestamptz not null default now(),
    unique (business_id, id),
    unique (business_id, sku),
    foreign key (business_id, product_id) references products (business_id, id)
);
create index product_variants_barcode on product_variants (business_id, barcode) where barcode is not null;

create table modifier_groups (
    id              uuid primary key,
    business_id     uuid not null references businesses (id),
    name            text not null,
    min_select      smallint not null default 0 check (min_select >= 0),
    max_select      smallint not null default 1 check (max_select >= 1),
    archived_at     timestamptz,
    updated_at      timestamptz not null default now(),
    unique (business_id, id),
    check (min_select <= max_select)
);

create table modifiers (
    id              uuid primary key,
    business_id     uuid not null,
    group_id        uuid not null,
    name            text not null,
    price_delta     bigint not null default 0 check (price_delta >= 0),
    sort            integer not null default 0,
    archived_at     timestamptz,
    unique (business_id, id),
    foreign key (business_id, group_id) references modifier_groups (business_id, id)
);

create table product_modifier_groups (
    business_id     uuid not null,
    product_id      uuid not null,
    group_id        uuid not null,
    sort            integer not null default 0,
    primary key (product_id, group_id),
    foreign key (business_id, product_id) references products (business_id, id),
    foreign key (business_id, group_id) references modifier_groups (business_id, id)
);

-- ---------------------------------------------------------------------
-- Pelanggan
-- ---------------------------------------------------------------------

create table customers (
    id              uuid primary key,
    business_id     uuid not null references businesses (id),
    name            text not null,
    phone           text,
    note            text,
    receivable_limit bigint check (receivable_limit >= 0),
    created_by      uuid,
    created_at      timestamptz not null,
    recorded_at     timestamptz not null default now(),
    archived_at     timestamptz,
    unique (business_id, id)
);
create unique index customers_phone on customers (business_id, phone) where phone is not null;

-- ---------------------------------------------------------------------
-- Kas
-- ---------------------------------------------------------------------

create table cash_drawers (
    id              uuid primary key,
    business_id     uuid not null,
    outlet_id       uuid not null,
    name            text not null,
    device_id       uuid,
    created_at      timestamptz not null default now(),
    archived_at     timestamptz,
    unique (business_id, id),
    unique (device_id),
    foreign key (business_id, outlet_id) references outlets (business_id, id),
    foreign key (business_id, device_id) references devices (business_id, id)
);

create table shifts (
    id              uuid primary key,
    business_id     uuid not null,
    outlet_id       uuid not null,
    cash_drawer_id  uuid not null,
    device_id       uuid not null,
    status          text not null default 'open' check (status in ('open', 'closed')),
    opened_by       uuid not null,
    opened_at       timestamptz not null,
    opening_cash    bigint not null check (opening_cash >= 0),
    closed_by       uuid,
    closed_at       timestamptz,
    counted_cash    bigint check (counted_cash >= 0),
    expected_cash   bigint,
    variance        bigint,
    close_note      text,
    recorded_at     timestamptz not null default now(),
    unique (business_id, id),
    foreign key (business_id, outlet_id) references outlets (business_id, id),
    foreign key (business_id, cash_drawer_id) references cash_drawers (business_id, id),
    foreign key (business_id, device_id) references devices (business_id, id),
    foreign key (business_id, opened_by) references memberships (business_id, id),
    foreign key (business_id, closed_by) references memberships (business_id, id),
    check ((status = 'open' and closed_at is null) or (status = 'closed' and closed_at is not null and counted_cash is not null))
);
create unique index shifts_one_open_per_drawer on shifts (cash_drawer_id) where status = 'open';

create table cash_movements (
    id              uuid primary key,
    business_id     uuid not null,
    outlet_id       uuid not null,
    shift_id        uuid not null,
    device_id       uuid not null,
    kind            text not null check (kind in ('pay_in', 'pay_out', 'no_sale_open')),
    amount          bigint not null check (amount >= 0),
    category        text,
    note            text,
    created_by      uuid not null,
    approved_by     uuid,
    created_at      timestamptz not null,
    recorded_at     timestamptz not null default now(),
    unique (business_id, id),
    foreign key (business_id, shift_id) references shifts (business_id, id),
    foreign key (business_id, created_by) references memberships (business_id, id),
    foreign key (business_id, approved_by) references memberships (business_id, id),
    check (kind <> 'no_sale_open' or amount = 0)
);

-- ---------------------------------------------------------------------
-- Penjualan
-- ---------------------------------------------------------------------

create table orders (
    id                  uuid primary key,
    business_id         uuid not null,
    outlet_id           uuid not null,
    device_id           uuid not null,
    shift_id            uuid,
    number              text not null,
    channel             text not null default 'pos' check (channel in ('pos', 'kiosk', 'qr', 'online')),
    order_type          text check (order_type in ('dine_in', 'takeaway', 'delivery')),
    label               text,
    customer_id         uuid,
    parent_order_id     uuid,
    status              text not null check (status in ('open', 'paid', 'partially_refunded', 'refunded', 'voided')),
    -- tarif yang disalin saat pesanan dibuat
    tax_rate_bp         integer not null,
    tax_inclusive       boolean not null,
    tax_includes_service boolean not null,
    service_charge_bp   integer not null,
    rounding_mode       text not null,
    rounding_unit       integer not null,
    -- total, dihitung ulang server
    subtotal            bigint not null default 0,
    discount_total      bigint not null default 0,
    service_charge_total bigint not null default 0,
    tax_total           bigint not null default 0,
    rounding            bigint not null default 0,
    total               bigint not null default 0,
    paid_total          bigint not null default 0,
    refunded_total      bigint not null default 0,
    total_mismatch      boolean not null default false,
    created_by          uuid not null,
    created_at          timestamptz not null,
    closed_by           uuid,
    closed_at           timestamptz,
    voided_by           uuid,
    void_approved_by    uuid,
    void_reason         text,
    voided_at           timestamptz,
    ext                 jsonb not null default '{}',
    version             integer not null default 1,
    recorded_at         timestamptz not null default now(),
    unique (business_id, id),
    unique (business_id, number),
    foreign key (business_id, outlet_id) references outlets (business_id, id),
    foreign key (business_id, device_id) references devices (business_id, id),
    foreign key (business_id, shift_id) references shifts (business_id, id),
    foreign key (business_id, customer_id) references customers (business_id, id),
    foreign key (business_id, parent_order_id) references orders (business_id, id),
    foreign key (business_id, created_by) references memberships (business_id, id),
    check (status <> 'voided' or (void_reason is not null and voided_by is not null))
);
create index orders_outlet_closed on orders (business_id, outlet_id, closed_at);
create index orders_open on orders (business_id, outlet_id) where status = 'open';
create index orders_customer on orders (business_id, customer_id) where customer_id is not null;

create table order_lines (
    id                  uuid primary key,
    business_id         uuid not null,
    order_id            uuid not null,
    variant_id          uuid not null,
    product_name        text not null,
    variant_name        text not null default '',
    category_id         uuid,
    qty                 numeric(12, 3) not null check (qty > 0),
    unit_price          bigint not null check (unit_price >= 0),
    modifiers           jsonb not null default '[]',
    modifiers_total     bigint not null default 0,
    gross               bigint not null,
    line_discount       bigint not null default 0,
    order_discount_alloc bigint not null default 0,
    net                 bigint not null,
    tax_alloc           bigint not null default 0,
    tax_exempt          boolean not null default false,
    cost_snapshot       bigint,
    note                text,
    status              text not null default 'active' check (status in ('active', 'voided')),
    sent_at             timestamptz,
    voided_by           uuid,
    void_approved_by    uuid,
    void_reason         text,
    created_by          uuid not null,
    created_at          timestamptz not null,
    ext                 jsonb not null default '{}',
    unique (business_id, id),
    foreign key (business_id, order_id) references orders (business_id, id),
    foreign key (business_id, variant_id) references product_variants (business_id, id),
    check (status <> 'voided' or (void_reason is not null and voided_by is not null))
);
create index order_lines_order on order_lines (business_id, order_id);
create index order_lines_variant on order_lines (business_id, variant_id);

create table order_discounts (
    id              uuid primary key,
    business_id     uuid not null,
    order_id        uuid not null,
    order_line_id   uuid,
    kind            text not null check (kind in ('percent', 'amount')),
    value           bigint not null check (value >= 0),
    amount          bigint not null check (amount >= 0),
    reason          text,
    created_by      uuid not null,
    approved_by     uuid,
    created_at      timestamptz not null,
    unique (business_id, id),
    foreign key (business_id, order_id) references orders (business_id, id),
    foreign key (business_id, order_line_id) references order_lines (business_id, id)
);

create table receivables (
    id              uuid primary key,
    business_id     uuid not null,
    customer_id     uuid not null,
    order_id        uuid not null,
    amount          bigint not null check (amount > 0),
    paid_amount     bigint not null default 0 check (paid_amount >= 0),
    due_date        date not null,
    status          text not null default 'open' check (status in ('open', 'paid', 'written_off')),
    written_off_by  uuid,
    written_off_reason text,
    created_by      uuid not null,
    approved_by     uuid,
    created_at      timestamptz not null,
    recorded_at     timestamptz not null default now(),
    unique (business_id, id),
    unique (business_id, order_id),
    foreign key (business_id, customer_id) references customers (business_id, id),
    foreign key (business_id, order_id) references orders (business_id, id),
    check (paid_amount <= amount)
);
create index receivables_open_due on receivables (business_id, due_date) where status = 'open';

create table payments (
    id              uuid primary key,
    business_id     uuid not null,
    outlet_id       uuid not null,
    device_id       uuid,
    shift_id        uuid,
    order_id        uuid,
    receivable_id   uuid,
    method_code     text not null,
    provider_code   text,
    status          text not null default 'captured' check (status in ('captured', 'voided')),
    amount          bigint not null check (amount > 0),
    tendered        bigint check (tendered >= 0),
    change_due      bigint check (change_due >= 0),
    reference       text,
    provider_fee    bigint,
    intent_id       uuid,
    orphan          boolean not null default false,
    created_by      uuid,
    created_at      timestamptz not null,
    recorded_at     timestamptz not null default now(),
    ext             jsonb not null default '{}',
    unique (business_id, id),
    foreign key (business_id, order_id) references orders (business_id, id),
    foreign key (business_id, receivable_id) references receivables (business_id, id),
    foreign key (business_id, shift_id) references shifts (business_id, id),
    -- pembayaran untuk pesanan, untuk pelunasan kasbon, atau yatim (QRIS tanpa pesanan)
    check (num_nonnulls(order_id, receivable_id) <= 1),
    check (orphan or num_nonnulls(order_id, receivable_id) = 1),
    check (method_code <> 'cash' or (tendered is not null and change_due is not null))
);
create index payments_order on payments (business_id, order_id);
create index payments_shift on payments (business_id, shift_id) where shift_id is not null;

create table payment_intents (
    id              uuid primary key,
    business_id     uuid not null references businesses (id),
    outlet_id       uuid not null,
    device_id       uuid not null,
    order_id        uuid,              -- sengaja tanpa kunci asing; lihat data-model.md bagian 3
    method_code     text not null,
    provider_code   text not null,
    amount          bigint not null check (amount > 0),
    status          text not null default 'pending'
                    check (status in ('pending', 'captured', 'expired', 'cancelled', 'failed')),
    provider_ref    text,
    qr_payload      text,
    expires_at      timestamptz not null,
    captured_at     timestamptz,
    payment_id      uuid,
    created_by      uuid not null,
    created_at      timestamptz not null default now(),
    unique (business_id, id),
    unique (provider_code, provider_ref)
);
create index payment_intents_pending on payment_intents (business_id, status) where status = 'pending';

create table refunds (
    id              uuid primary key,
    business_id     uuid not null,
    outlet_id       uuid not null,
    device_id       uuid not null,
    shift_id        uuid,
    order_id        uuid not null,
    reason_code     text not null check (reason_code in ('returned', 'wrong_order', 'overpaid', 'other')),
    reason_note     text,
    restock         boolean not null default true,
    total           bigint not null check (total > 0),
    created_by      uuid not null,
    approved_by     uuid not null,
    created_at      timestamptz not null,
    recorded_at     timestamptz not null default now(),
    unique (business_id, id),
    foreign key (business_id, order_id) references orders (business_id, id),
    foreign key (business_id, shift_id) references shifts (business_id, id),
    foreign key (business_id, created_by) references memberships (business_id, id),
    foreign key (business_id, approved_by) references memberships (business_id, id),
    check (reason_code <> 'other' or reason_note is not null)
);

create table refund_lines (
    id              uuid primary key,
    business_id     uuid not null,
    refund_id       uuid not null,
    order_line_id   uuid not null,
    qty             numeric(12, 3) not null check (qty > 0),
    amount          bigint not null check (amount >= 0),
    tax_amount      bigint not null default 0,
    unique (business_id, id),
    foreign key (business_id, refund_id) references refunds (business_id, id),
    foreign key (business_id, order_line_id) references order_lines (business_id, id)
);

create table refund_payments (
    id              uuid primary key,
    business_id     uuid not null,
    refund_id       uuid not null,
    method_code     text not null,
    amount          bigint not null check (amount > 0),
    manual          boolean not null default true,
    reference       text,
    unique (business_id, id),
    foreign key (business_id, refund_id) references refunds (business_id, id)
);

-- ---------------------------------------------------------------------
-- Stok
-- ---------------------------------------------------------------------

create table stock_movements (
    id              uuid primary key,
    business_id     uuid not null,
    outlet_id       uuid not null,
    variant_id      uuid not null,
    qty_delta       numeric(14, 3) not null check (qty_delta <> 0),
    reason          text not null check (reason in
                    ('sale', 'refund', 'void', 'adjustment_in', 'adjustment_out', 'opname',
                     'purchase', 'transfer_in', 'transfer_out', 'initial')),
    ref_type        text,
    ref_id          uuid,
    note            text,
    created_by      uuid,
    device_id       uuid,
    created_at      timestamptz not null,
    recorded_at     timestamptz not null default now(),
    unique (business_id, id),
    foreign key (business_id, outlet_id) references outlets (business_id, id),
    foreign key (business_id, variant_id) references product_variants (business_id, id)
);
create index stock_movements_variant on stock_movements (business_id, outlet_id, variant_id, created_at);

create table stock_balances (
    business_id     uuid not null,
    outlet_id       uuid not null,
    variant_id      uuid not null,
    on_hand         numeric(14, 3) not null default 0,
    updated_at      timestamptz not null default now(),
    primary key (business_id, outlet_id, variant_id),
    foreign key (business_id, outlet_id) references outlets (business_id, id),
    foreign key (business_id, variant_id) references product_variants (business_id, id)
);

create table stock_counts (
    id              uuid primary key,
    business_id     uuid not null,
    outlet_id       uuid not null,
    status          text not null default 'draft' check (status in ('draft', 'completed', 'cancelled')),
    started_at      timestamptz not null,
    completed_at    timestamptz,
    created_by      uuid not null,
    unique (business_id, id),
    foreign key (business_id, outlet_id) references outlets (business_id, id)
);

create table stock_count_lines (
    business_id     uuid not null,
    stock_count_id  uuid not null,
    variant_id      uuid not null,
    counted_qty     numeric(14, 3) not null,
    system_qty_at_start numeric(14, 3),
    primary key (stock_count_id, variant_id),
    foreign key (business_id, stock_count_id) references stock_counts (business_id, id),
    foreign key (business_id, variant_id) references product_variants (business_id, id)
);

-- ---------------------------------------------------------------------
-- Pembayaran: metode, rute, penyedia
-- ---------------------------------------------------------------------

create table payment_methods (
    business_id     uuid not null references businesses (id),
    code            text not null check (code ~ '^[a-z][a-z0-9_]{1,31}$'),
    name            text not null,
    kind            text not null check (kind in ('cash', 'qris', 'manual', 'receivable')),
    enabled         boolean not null default true,
    sort            integer not null default 0,
    primary key (business_id, code)
);

create table payment_provider_accounts (
    id              uuid primary key,
    business_id     uuid not null references businesses (id),
    provider_code   text not null,
    status          text not null default 'pending' check (status in ('pending', 'active', 'suspended')),
    merchant_ref    text,
    credentials_ref text,             -- rujukan ke secret manager, bukan rahasia itu sendiri
    created_at      timestamptz not null default now(),
    unique (business_id, id),
    unique (business_id, provider_code)
);

create table payment_routes (
    business_id     uuid not null references businesses (id),
    outlet_id       uuid,               -- kosong berarti berlaku untuk semua outlet
    method_code     text not null,
    provider_code   text not null,
    priority        smallint not null default 1,
    enabled         boolean not null default true,
    foreign key (business_id, method_code) references payment_methods (business_id, code)
);
create unique index payment_routes_unique
    on payment_routes (business_id, coalesce(outlet_id, '00000000-0000-0000-0000-000000000000'::uuid), method_code, priority);

-- Notifikasi penyedia diterima sebelum usaha diketahui: tanpa RLS.
create table payment_webhook_inbox (
    id              bigserial primary key,
    provider_code   text not null,
    provider_event_id text not null,
    signature_valid boolean not null,
    payload         jsonb not null,
    received_at     timestamptz not null default now(),
    processed_at    timestamptz,
    error           text,
    unique (provider_code, provider_event_id)
);

-- ---------------------------------------------------------------------
-- Modul
-- ---------------------------------------------------------------------

create table business_modules (
    business_id     uuid not null references businesses (id),
    module_key      text not null,
    status          text not null check (status in ('trial', 'active', 'disabled')),
    trial_ends_at   timestamptz,
    enabled_at      timestamptz,
    disabled_at     timestamptz,
    settings        jsonb not null default '{}',
    primary key (business_id, module_key)
);

-- ---------------------------------------------------------------------
-- Platform: audit, outbox, sinkron
-- ---------------------------------------------------------------------

create table audit_log (
    id              bigserial primary key,
    business_id     uuid not null references businesses (id),
    actor_membership_id uuid,
    actor_user_id   uuid,
    approved_by     uuid,
    device_id       uuid,
    action          text not null,
    target_type     text,
    target_id       uuid,
    data            jsonb not null default '{}',
    created_at      timestamptz not null default now()
);
create index audit_log_business_time on audit_log (business_id, created_at desc);

create table outbox_events (
    id              uuid primary key,
    business_id     uuid not null references businesses (id),
    type            text not null,
    version         smallint not null default 1,
    outlet_id       uuid,
    device_id       uuid,
    actor_id        uuid,
    occurred_at     timestamptz not null,
    recorded_at     timestamptz not null default now(),
    payload         jsonb not null,
    published_at    timestamptz
);
create index outbox_unpublished on outbox_events (recorded_at) where published_at is null;

-- Urutan perubahan untuk penarikan sinkron (pull). seq bersifat global
-- dan monoton; perangkat menyimpan seq terakhir sebagai kursor.
create table change_log (
    seq             bigserial primary key,
    business_id     uuid not null references businesses (id),
    outlet_id       uuid,
    entity          text not null,
    entity_id       uuid not null,
    op              text not null check (op in ('upsert', 'archive')),
    changed_at      timestamptz not null default now()
);
create index change_log_business_seq on change_log (business_id, seq);

-- Idempotensi push: satu baris per mutasi yang pernah diterima.
create table sync_receipts (
    mutation_id     uuid primary key,
    business_id     uuid not null references businesses (id),
    device_id       uuid not null,
    device_seq      bigint not null,
    type            text not null,
    result          text not null check (result in ('applied', 'duplicate', 'rejected', 'needs_review')),
    error_code      text,
    received_at     timestamptz not null default now(),
    unique (device_id, device_seq)
);

-- =====================================================================
-- Row Level Security
-- =====================================================================

create or replace function app_business_id() returns uuid
    language sql stable
    as $$ select nullif(current_setting('app.business_id', true), '')::uuid $$;

do $$
declare
    t text;
    tenant_tables text[] := array[
        'business_settings', 'outlets', 'memberships', 'membership_outlets', 'devices',
        'categories', 'products', 'product_variants', 'modifier_groups', 'modifiers',
        'product_modifier_groups', 'customers', 'cash_drawers', 'shifts', 'cash_movements',
        'orders', 'order_lines', 'order_discounts', 'receivables', 'payments',
        'payment_intents', 'refunds', 'refund_lines', 'refund_payments',
        'stock_movements', 'stock_balances', 'stock_counts', 'stock_count_lines',
        'payment_methods', 'payment_provider_accounts', 'payment_routes',
        'business_modules', 'audit_log', 'outbox_events', 'change_log', 'sync_receipts'
    ];
begin
    foreach t in array tenant_tables loop
        execute format('alter table %I enable row level security', t);
        execute format('alter table %I force row level security', t);
        execute format(
            'create policy tenant_isolation on %I using (business_id = app_business_id()) with check (business_id = app_business_id())',
            t);
    end loop;
end
$$;

alter table businesses enable row level security;
alter table businesses force row level security;
create policy tenant_isolation on businesses
    using (id = app_business_id())
    with check (id = app_business_id());

-- Log audit hanya boleh ditambah, tidak diubah atau dihapus.
create or replace function forbid_change() returns trigger
    language plpgsql
    as $$ begin raise exception '% tidak boleh diubah atau dihapus', tg_table_name; end $$;

create trigger audit_log_append_only
    before update or delete on audit_log
    for each row execute function forbid_change();

create trigger stock_movements_append_only
    before update or delete on stock_movements
    for each row execute function forbid_change();

create trigger cash_movements_append_only
    before update or delete on cash_movements
    for each row execute function forbid_change();

-- Catatan: pesanan, baris, dan pembayaran boleh berubah status sesuai
-- mesin status di data-model.md, tetapi tidak boleh dihapus.
create trigger orders_no_delete before delete on orders
    for each row execute function forbid_change();
create trigger order_lines_no_delete before delete on order_lines
    for each row execute function forbid_change();
create trigger payments_no_delete before delete on payments
    for each row execute function forbid_change();
create trigger refunds_append_only before update or delete on refunds
    for each row execute function forbid_change();

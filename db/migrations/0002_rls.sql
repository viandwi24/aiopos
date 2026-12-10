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

-- 0018: indexes for the standard reports (CORE-31) and the owner summary (CORE-32). Expand only: no
-- table, column, view or policy changes, so row level security is untouched. Every index starts
-- with business_id. Queries: apps/api/queries/reports/standard.sql.

-- Sales of a range for every outlet (orders_outlet_closed needs the outlet first).
create index if not exists orders_closed on orders (business_id, closed_at)
    where status in ('paid', 'partially_refunded', 'refunded');
-- Voids of a range per cashier ("Shift dan kasir").
create index if not exists orders_voided on orders (business_id, voided_at) where status = 'voided';
create index if not exists order_lines_voided on order_lines (business_id, voided_at) where status = 'voided';
-- Shifts opened in a range for every outlet (shifts_outlet_opened needs the outlet first).
create index if not exists shifts_opened on shifts (business_id, opened_at);
-- Receivables made in a range ("Kasbon") and settlements paid in a range ("Per metode bayar").
create index if not exists receivables_created on receivables (business_id, created_at);
create index if not exists payments_receivable_created on payments (business_id, created_at) where receivable_id is not null;

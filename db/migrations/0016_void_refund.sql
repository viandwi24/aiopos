-- Void (CORE-23, US-100) and refund (CORE-24, US-101) from the cashier's push. Design:
-- docs/specs/sales.md (CORE-23, CORE-24, "Batal: order.void", "Refund: refund.create").
-- The tables orders, order_lines, refunds, refund_lines and refund_payments exist since 0001; this
-- adds what the handlers store and closes the gaps in append-only protection. Expand only.
-- Not mirrored in docs/architecture/schema.sql (which stays equal to 0001 + 0002), like 0003 to 0015.

-- 1. A void reason is a code from a fixed list (void_reason) plus free text (void_reason_note,
--    required for "other"). order_lines had no time of the void.
alter table orders add column if not exists void_reason_note text;
alter table order_lines add column if not exists void_reason_note text;
alter table order_lines add column if not exists voided_at timestamptz;

-- 2. A refund keeps how its total is made, so the next refund of the same order can take the
--    remainder (data-model.md section 4.3), and the approval and the device's claims.
alter table refunds add column if not exists lines_amount bigint not null default 0;
alter table refunds add column if not exists service_charge bigint not null default 0;
alter table refunds add column if not exists tax bigint not null default 0;
alter table refunds add column if not exists rounding bigint not null default 0;
alter table refunds add column if not exists approval_id uuid;
alter table refunds add column if not exists ext jsonb not null default '{}';
alter table refund_payments add column if not exists created_at timestamptz;

do $$
begin
    if not exists (select 1 from pg_constraint where conname = 'refunds_ext_object') then
        alter table refunds add constraint refunds_ext_object check (jsonb_typeof(ext) = 'object');
    end if;
    -- Never more back than was paid (CORE-24 rule 7). The handler checks it first, under a lock on
    -- the order; this is the last line of defence.
    if not exists (select 1 from pg_constraint where conname = 'orders_refund_within_paid') then
        alter table orders add constraint orders_refund_within_paid
            check (refunded_total >= 0 and refunded_total <= paid_total);
    end if;
    if not exists (select 1 from pg_constraint where conname = 'refund_lines_once_per_refund') then
        alter table refund_lines add constraint refund_lines_once_per_refund unique (business_id, refund_id, order_line_id);
    end if;
end
$$;

-- 3. Lines and payments of a refund are as final as the refund (ADR-0007): never changed or deleted.
drop trigger if exists refund_lines_append_only on refund_lines;
create trigger refund_lines_append_only before update or delete on refund_lines
    for each row execute function forbid_change();
drop trigger if exists refund_payments_append_only on refund_payments;
create trigger refund_payments_append_only before update or delete on refund_payments
    for each row execute function forbid_change();

-- 4. Reads: the refunds of an order, of a shift (cash drawer), of a day (reports), of a line.
create index if not exists refunds_order on refunds (business_id, order_id);
create index if not exists refunds_created on refunds (business_id, created_at);
create index if not exists refunds_shift on refunds (business_id, shift_id) where shift_id is not null;
create index if not exists refund_lines_order_line on refund_lines (business_id, order_line_id);
create index if not exists refund_payments_refund on refund_payments (business_id, refund_id);

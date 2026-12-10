-- Stock ledger at work (CORE-28, CORE-29, docs/specs/stock.md, ADR-0008). Expand only.
--
-- The tables stock_movements, stock_balances, stock_counts and stock_count_lines exist since 0001
-- (RLS in 0002, stock_movements append-only by trigger). This adds what the stock domain needs to
-- write them exactly once and to explain each row.

-- 1. Which source line a movement answers: the order line of a sale or void, the refund line of a
--    refund. A redelivered event (at-least-once dispatch, docs/architecture/events.md) then finds
--    the movement already there and moves nothing (unique index below).
alter table stock_movements add column if not exists ref_line_id uuid;
create unique index if not exists stock_movements_source_line
    on stock_movements (business_id, reason, ref_line_id) where ref_line_id is not null;

-- 2. The reason an admin or a cashier gives for a manual adjustment (CORE-29 rule 1). The ledger
--    reason stays adjustment_in or adjustment_out by the sign; this says why.
alter table stock_movements add column if not exists adjust_reason text;
do $$
begin
    if not exists (select 1 from pg_constraint where conname = 'stock_movements_adjust_reason') then
        alter table stock_movements add constraint stock_movements_adjust_reason
            check (adjust_reason in ('received', 'damaged', 'lost', 'correction'));
    end if;
end
$$;

-- 3. One opname movement per variant and count (CORE-29 criterion), whatever retries happen.
create unique index if not exists stock_movements_count_variant
    on stock_movements (business_id, ref_id, variant_id) where reason = 'opname';

-- History of the whole business, newest first (admin list without a variant filter).
create index if not exists stock_movements_recent on stock_movements (business_id, created_at desc, id desc);

-- 4. Stock counts (opname): a note, who finished or cancelled, and one draft per outlet at a time
--    (two counts of the same shelf at once would each correct the other's difference).
alter table stock_counts add column if not exists note text;
alter table stock_counts add column if not exists closed_by uuid;
create unique index if not exists stock_counts_one_draft on stock_counts (business_id, outlet_id) where status = 'draft';
create index if not exists stock_counts_recent on stock_counts (business_id, started_at desc);

alter table stock_count_lines add column if not exists counted_by uuid;
alter table stock_count_lines add column if not exists updated_at timestamptz not null default now();
do $$
begin
    if not exists (select 1 from pg_constraint where conname = 'stock_count_lines_counted_nonneg') then
        alter table stock_count_lines add constraint stock_count_lines_counted_nonneg check (counted_qty >= 0);
    end if;
end
$$;

-- A count is a record of what was found on the shelf: it is finished or cancelled, never deleted.
drop trigger if exists stock_counts_no_delete on stock_counts;
create trigger stock_counts_no_delete before delete on stock_counts
    for each row execute function forbid_change();

-- Opname and sales that sync late (CORE-29, docs/specs/stock.md, ADR-0008). Expand only.
--
-- A sale (or void, or restocked refund) that happened on a tablet before a stock count started,
-- but reached the server after that count was finished, was missing from the count's "system
-- quantity at start" while the shelf already reflected it: the opname movement took it into
-- account once and the late sale movement took it a second time. The ledger stays append-only, so
-- the fix is a new movement reason: opname_late_sync, which cancels the late movement's effect on
-- the counted balance (one per late source movement, ref_line_id = that movement's id, enforced by
-- the existing unique index stock_movements_source_line).
--
-- Widening an in-list check: the old constraint is replaced by a superset. Added NOT VALID and then
-- validated so the table is not locked against writes during the scan.
alter table stock_movements drop constraint if exists stock_movements_reason_check;
alter table stock_movements add constraint stock_movements_reason_check check (reason in
    ('sale', 'refund', 'void', 'adjustment_in', 'adjustment_out', 'opname',
     'purchase', 'transfer_in', 'transfer_out', 'initial', 'opname_late_sync')) not valid;
alter table stock_movements validate constraint stock_movements_reason_check;

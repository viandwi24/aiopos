-- Shift and cash (docs/specs/cash.md). Called inside tenant.Tx, where RLS enforces the business;
-- business_id is still passed and must equal the transaction's.

-- name: GetMember :one
-- The member a mutation says acted (or approved), and whether they may work in the outlet of the device.
select m.id, m.role, m.status, m.permissions_add, m.permissions_remove,
       (m.all_outlets or exists (
            select 1 from membership_outlets mo
            where mo.membership_id = m.id and mo.outlet_id = @outlet_id)) as outlet_ok
from memberships m
where m.business_id = @business_id and m.id = @id;

-- name: GetDrawerOfDevice :one
select id from cash_drawers
where business_id = @business_id and device_id = @device_id and archived_at is null;

-- name: GetOpenShiftOfDrawer :one
select id from shifts
where business_id = @business_id and cash_drawer_id = @cash_drawer_id and status = 'open';

-- name: GetShiftForUpdate :one
select id, outlet_id, cash_drawer_id, device_id, status, opened_by, opened_at, opening_cash,
       closed_by, closed_at, counted_cash, expected_cash, variance, close_note, review_code, note_required
from shifts
where business_id = @business_id and id = @id
for update;

-- name: InsertShift :execrows
-- Any unique clash (the id, or a second open shift on the drawer) inserts nothing: zero rows.
insert into shifts (id, business_id, outlet_id, cash_drawer_id, device_id, status, review_code, opened_by, opened_at, opening_cash)
values (@id, @business_id, @outlet_id, @cash_drawer_id, @device_id, @status, @review_code, @opened_by, @opened_at, @opening_cash)
on conflict do nothing;

-- name: CloseShift :exec
update shifts
set status = 'closed', closed_by = @closed_by, closed_at = @closed_at, counted_cash = @counted_cash,
    counted_detail = @counted_detail, expected_cash = @expected_cash, variance = @variance,
    close_note = @close_note, note_required = @note_required
where business_id = @business_id and id = @id and status in ('open', 'conflict');

-- name: SetShiftNote :exec
update shifts
set close_note = @close_note, note_required = false
where business_id = @business_id and id = @id and status = 'closed' and note_required;

-- name: GetCashSettings :one
select cash_variance_note_threshold, blind_close from business_settings where business_id = @business_id;

-- name: ShiftCashTotals :one
-- The parts of "kas seharusnya" (CORE-25 rule 5). Cash payments hold the amount net of change.
select s.opening_cash,
       coalesce((select sum(p.amount) from payments p
                 where p.business_id = s.business_id and p.shift_id = s.id and p.method_code = 'cash'
                   and p.status = 'captured' and p.receivable_id is null), 0)::bigint as cash_sales,
       coalesce((select sum(p.amount) from payments p
                 where p.business_id = s.business_id and p.shift_id = s.id and p.method_code = 'cash'
                   and p.status = 'captured' and p.receivable_id is not null), 0)::bigint as receivable_cash,
       coalesce((select sum(c.amount) from cash_movements c
                 where c.business_id = s.business_id and c.shift_id = s.id and c.kind = 'pay_in'), 0)::bigint as pay_in,
       coalesce((select sum(c.amount) from cash_movements c
                 where c.business_id = s.business_id and c.shift_id = s.id and c.kind = 'pay_out'), 0)::bigint as pay_out,
       coalesce((select sum(rp.amount) from refunds r
                 join refund_payments rp on rp.business_id = r.business_id and rp.refund_id = r.id
                 where r.business_id = s.business_id and r.shift_id = s.id and rp.method_code = 'cash'), 0)::bigint as refunds_cash
from shifts s
where s.business_id = @business_id and s.id = @id;

-- name: GetMovement :one
select id, shift_id from cash_movements where business_id = @business_id and id = @id;

-- name: InsertMovement :execrows
insert into cash_movements (id, business_id, outlet_id, shift_id, device_id, kind, amount, category, note, created_by, approved_by, created_at)
values (@id, @business_id, @outlet_id, @shift_id, @device_id, @kind, @amount, @category, @note, @created_by, @approved_by, @created_at)
on conflict do nothing;

-- name: InsertAudit :exec
insert into audit_log (business_id, actor_membership_id, approved_by, device_id, action, target_type, target_id, data)
values (@business_id, @actor_membership_id, @approved_by, @device_id, @action, 'shift', @target_id, @data);


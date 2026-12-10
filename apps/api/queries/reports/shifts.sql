-- Owner views of shifts (US-093, CORE-25/27) and the shift report. Read only, inside a tenant read
-- transaction.

-- name: ListShifts :many
-- Newest first by opened_at, then id. outlet_ids null: every outlet; empty: none. member_id: only the
-- shifts this person opened or closed (report.view_own_shift). after_id: the last row of the
-- previous page.
select s.id, s.outlet_id, o.name as outlet_name, s.device_id, d.code as device_code, d.name as device_name,
       s.status, s.review_code, s.opened_by, ob.display_name as opened_by_name, s.opened_at, s.opening_cash,
       s.closed_by, cb.display_name as closed_by_name, s.closed_at, s.counted_cash, s.expected_cash, s.variance,
       s.note_required, s.close_note
from shifts s
join outlets o on o.business_id = s.business_id and o.id = s.outlet_id
join devices d on d.business_id = s.business_id and d.id = s.device_id
join memberships ob on ob.business_id = s.business_id and ob.id = s.opened_by
left join memberships cb on cb.business_id = s.business_id and cb.id = s.closed_by
where s.business_id = @business_id
  and (sqlc.narg(id)::uuid is null or s.id = sqlc.narg(id)::uuid)
  and (sqlc.narg(outlet_ids)::uuid[] is null or s.outlet_id = any(sqlc.narg(outlet_ids)::uuid[]))
  and (sqlc.narg(status)::text is null or s.status = sqlc.narg(status)::text)
  and (sqlc.narg(device_id)::uuid is null or s.device_id = sqlc.narg(device_id)::uuid)
  and (sqlc.narg(member_id)::uuid is null or s.opened_by = sqlc.narg(member_id)::uuid or s.closed_by = sqlc.narg(member_id)::uuid)
  and (sqlc.narg(from_ts)::timestamptz is null or s.opened_at >= sqlc.narg(from_ts)::timestamptz)
  and (sqlc.narg(to_ts)::timestamptz is null or s.opened_at < sqlc.narg(to_ts)::timestamptz)
  and (sqlc.narg(after_id)::uuid is null or (s.opened_at, s.id) < (
        select a.opened_at, a.id from shifts a where a.business_id = @business_id and a.id = sqlc.narg(after_id)::uuid))
order by s.opened_at desc, s.id desc
limit @lim;

-- name: ListShiftMovements :many
select c.id, c.kind, c.amount, c.category, c.note, c.created_by, cm.display_name as created_by_name,
       c.approved_by, am.display_name as approved_by_name, c.created_at
from cash_movements c
join memberships cm on cm.business_id = c.business_id and cm.id = c.created_by
left join memberships am on am.business_id = c.business_id and am.id = c.approved_by
where c.business_id = @business_id and c.shift_id = @shift_id
order by c.created_at, c.id;

-- name: ShiftPaymentsByMethod :many
-- Captured payments of sales taken in the shift, per method (cash is net of change). Kasbon
-- repayments are not sales: they are in ShiftRepaymentsByMethod. Cash here = cash_sales of
-- ShiftCashParts.
select p.method_code, count(*)::bigint as payment_count, coalesce(sum(p.amount), 0)::bigint as amount
from payments p
where p.business_id = @business_id and p.shift_id = @shift_id and p.status = 'captured' and p.receivable_id is null
group by p.method_code
order by p.method_code;

-- name: ShiftRepaymentsByMethod :many
-- Kasbon repayments taken in the shift, per method. Cash here = receivable_cash of ShiftCashParts.
select p.method_code, count(*)::bigint as payment_count, coalesce(sum(p.amount), 0)::bigint as amount
from payments p
where p.business_id = @business_id and p.shift_id = @shift_id and p.status = 'captured' and p.receivable_id is not null
group by p.method_code
order by p.method_code;

-- name: ShiftOrderStats :one
-- Sales closed in the shift (paid or later refunded) and voided orders.
select count(*) filter (where o.status in ('paid', 'partially_refunded', 'refunded'))::bigint as order_count,
       coalesce(sum(o.total) filter (where o.status in ('paid', 'partially_refunded', 'refunded')), 0)::bigint as sales_total,
       count(*) filter (where o.status = 'voided')::bigint as void_count
from orders o
where o.business_id = @business_id and o.shift_id = @shift_id;

-- name: ShiftCashParts :one
-- The parts of "kas seharusnya" (CORE-25 rule 5), the same sums as ShiftCashTotals in
-- queries/cash/cash.sql (what shift.close stores). Keep the two equal; a test compares them.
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


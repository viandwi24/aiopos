-- Module finance.accounting (MOD-09). Every query runs inside a tenant transaction: row level
-- security decides the business, business_id is still named so the indexes lead with it.
-- The source readers below read core and module tables (orders, payments, refunds, cash, kasbon,
-- purchasing) the same way the recipes module reads orders: the journal is derived from stored
-- rows, never from an event payload alone, so an event and a backfill write the same entry.
-- Days are in the business time zone: (ts at time zone businesses.timezone)::date.

-- name: GetSettings :one
select business_id, start_at, backfilled_at from accounting_settings where business_id = @business_id;

-- name: InsertSettings :exec
insert into accounting_settings (business_id, start_at) values (@business_id, @start_at)
on conflict (business_id) do nothing;

-- name: ModuleEnabledAt :one
select coalesce(enabled_at, now())::timestamptz as enabled_at
from business_modules where business_id = @business_id and module_key = @module_key;

-- name: MarkBackfilled :exec
update accounting_settings set backfilled_at = @at where business_id = @business_id;

-- name: BusinessTimezone :one
select timezone from businesses where id = @business_id;

-- name: SeedAccount :exec
insert into accounting_accounts (id, business_id, code, name, type, system_key)
values (@id, @business_id, @code, @name, @type, @system_key)
on conflict do nothing;

-- name: ListAccounts :many
select id, code, name, type, system_key, archived_at, created_at
from accounting_accounts
where business_id = @business_id and (@include_archived::boolean or archived_at is null)
order by code, id;

-- name: GetAccount :one
select id, code, name, type, system_key, archived_at, created_at
from accounting_accounts where business_id = @business_id and id = @id;

-- name: InsertAccount :one
insert into accounting_accounts (id, business_id, code, name, type)
values (@id, @business_id, @code, @name, @type)
on conflict (id) do nothing
returning id, code, name, type, system_key, archived_at, created_at;

-- name: UpdateAccount :one
update accounting_accounts
set code = @code, name = @name, archived_at = @archived_at, updated_at = now()
where business_id = @business_id and id = @id
returning id, code, name, type, system_key, archived_at, created_at;

-- name: SystemAccounts :many
select id, system_key from accounting_accounts
where business_id = @business_id and system_key is not null;

-- name: InsertEntry :one
-- Null (no rows) when the source was journaled before: that is the idempotency of every writer.
insert into accounting_entries (id, business_id, outlet_id, entry_date, occurred_at, source_type, source_id, kind, reverses_entry_id, memo, created_by)
values (@id, @business_id, @outlet_id, @entry_date, @occurred_at, @source_type, @source_id, @kind, @reverses_entry_id, @memo, @created_by)
on conflict (business_id, source_type, source_id, kind) do nothing
returning id;

-- name: InsertLine :exec
insert into accounting_lines (id, business_id, entry_id, line_no, account_id, debit, credit, memo)
values (@id, @business_id, @entry_id, @line_no, @account_id, @debit, @credit, @memo);

-- name: InsertPaymentMark :one
insert into accounting_payment_marks (business_id, payment_id, entry_id) values (@business_id, @payment_id, @entry_id)
on conflict do nothing
returning payment_id;

-- name: EntryBySource :one
select id, outlet_id, entry_date, occurred_at, memo
from accounting_entries
where business_id = @business_id and source_type = @source_type and source_id = @source_id and kind = 'post';

-- name: GetEntry :one
select id, outlet_id, entry_date, occurred_at, source_type, source_id, kind, reverses_entry_id, memo, created_at
from accounting_entries where business_id = @business_id and id = @id;

-- name: EntryLinesRaw :many
select account_id, debit, credit, memo, line_no
from accounting_lines where business_id = @business_id and entry_id = @entry_id order by line_no;

-- name: ReversalOf :one
select id from accounting_entries where business_id = @business_id and reverses_entry_id = @entry_id;

-- name: OrderForJournal :one
select o.id, o.outlet_id, o.number, o.status, o.closed_at, o.tax_inclusive,
       o.discount_total, o.service_charge_total, o.tax_total, o.fee_total, o.total,
       (o.closed_at at time zone b.timezone)::date as local_date
from orders o join businesses b on b.id = o.business_id
where o.business_id = @business_id and o.id = @id;

-- name: OrderSums :one
-- gross of the active lines, and their cost of goods: cost_snapshot x qty, rounded half up per
-- line, only for lines that have a cost (the same rule as the core reports).
select coalesce(sum(gross), 0)::bigint as gross,
       coalesce(sum(case when cost_snapshot is null then 0 else round(cost_snapshot * qty) end), 0)::bigint as cogs
from order_lines where business_id = @business_id and order_id = @order_id and status = 'active';

-- name: OrderPaymentsToJournal :many
-- Captured payments of the order that no entry holds yet.
select p.id, p.method_code, p.amount, coalesce(m.kind, 'manual')::text as kind
from payments p
left join payment_methods m on m.business_id = p.business_id and m.code = p.method_code
where p.business_id = @business_id and p.order_id = @order_id and p.status = 'captured'
  and not exists (select 1 from accounting_payment_marks k where k.business_id = p.business_id and k.payment_id = p.id)
order by p.created_at, p.id;

-- name: PaymentForJournal :one
-- One payment of an order, with its kind and the day it was taken.
select p.id, p.order_id, p.outlet_id, p.method_code, p.amount, p.status, p.created_at,
       coalesce(m.kind, 'manual')::text as kind,
       (p.created_at at time zone b.timezone)::date as local_date
from payments p
join businesses b on b.id = p.business_id
left join payment_methods m on m.business_id = p.business_id and m.code = p.method_code
where p.business_id = @business_id and p.id = @id and p.order_id is not null;

-- name: RefundForJournal :one
select r.id, r.outlet_id, r.order_id, r.restock, r.lines_amount, r.service_charge, r.tax, r.fee_total, r.rounding, r.total, r.created_at,
       o.tax_inclusive, o.number as order_number,
       (r.created_at at time zone b.timezone)::date as local_date
from refunds r
join orders o on o.business_id = r.business_id and o.id = r.order_id
join businesses b on b.id = r.business_id
where r.business_id = @business_id and r.id = @id;

-- name: RefundPaymentsToJournal :many
select rp.method_code, sum(rp.amount)::bigint as amount, coalesce(m.kind, 'manual')::text as kind
from refund_payments rp
left join payment_methods m on m.business_id = rp.business_id and m.code = rp.method_code
where rp.business_id = @business_id and rp.refund_id = @refund_id
group by rp.method_code, m.kind
order by rp.method_code;

-- name: RefundCost :one
select coalesce(sum(case when ol.cost_snapshot is null then 0 else round(ol.cost_snapshot * rl.qty) end), 0)::bigint as cogs
from refund_lines rl
join order_lines ol on ol.business_id = rl.business_id and ol.id = rl.order_line_id
where rl.business_id = @business_id and rl.refund_id = @refund_id;

-- name: CashMovementForJournal :one
select c.id, c.outlet_id, c.kind, c.amount, c.category, c.created_at,
       (c.created_at at time zone b.timezone)::date as local_date
from cash_movements c join businesses b on b.id = c.business_id
where c.business_id = @business_id and c.id = @id;

-- name: ShiftForJournal :one
select s.id, s.outlet_id, s.status, s.closed_at, s.variance,
       (s.closed_at at time zone b.timezone)::date as local_date
from shifts s join businesses b on b.id = s.business_id
where s.business_id = @business_id and s.id = @id and s.status = 'closed' and s.closed_at is not null;

-- name: ReceivablePaymentForJournal :one
select p.id, p.outlet_id, p.method_code, p.amount, p.status, p.created_at,
       coalesce(m.kind, 'manual')::text as kind,
       (p.created_at at time zone b.timezone)::date as local_date
from payments p
join businesses b on b.id = p.business_id
left join payment_methods m on m.business_id = p.business_id and m.code = p.method_code
where p.business_id = @business_id and p.id = @id and p.receivable_id is not null;

-- name: WrittenOffForJournal :one
select r.id, o.outlet_id, r.written_off_amount, r.written_off_at,
       (r.written_off_at at time zone b.timezone)::date as local_date
from receivables r
join orders o on o.business_id = r.business_id and o.id = r.order_id
join businesses b on b.id = r.business_id
where r.business_id = @business_id and r.id = @id and r.status = 'written_off'
  and r.written_off_at is not null and r.written_off_amount > 0;

-- name: ReceiptForJournal :one
-- Purchasing (MOD-07): goods received on credit. Read only; the tables belong to that module.
select r.id, r.outlet_id, r.number, r.total, r.received_at,
       (r.received_at at time zone b.timezone)::date as local_date
from purchase_receipts r join businesses b on b.id = r.business_id
where r.business_id = @business_id and r.id = @id;

-- name: SupplierPaymentForJournal :one
select p.id, p.amount, p.method, p.paid_at, rc.outlet_id, rc.number as receipt_number,
       (p.paid_at at time zone b.timezone)::date as local_date
from supplier_payments p
join supplier_bills sb on sb.business_id = p.business_id and sb.id = p.bill_id
join purchase_receipts rc on rc.business_id = sb.business_id and rc.id = sb.receipt_id
join businesses b on b.id = p.business_id
where p.business_id = @business_id and p.id = @id;

-- name: PendingOrders :many
-- Backfill: paid orders since the start without a sale entry, oldest first.
select o.id from orders o
where o.business_id = @business_id and o.status in ('paid', 'partially_refunded', 'refunded')
  and o.closed_at >= @since
  and not exists (select 1 from accounting_entries e where e.business_id = o.business_id
                  and e.source_type = 'order' and e.source_id = o.id and e.kind = 'post')
order by o.closed_at, o.id
limit @max_rows;

-- name: PendingRefunds :many
select r.id from refunds r
where r.business_id = @business_id and r.created_at >= @since
  and not exists (select 1 from accounting_entries e where e.business_id = r.business_id
                  and e.source_type = 'refund' and e.source_id = r.id and e.kind = 'post')
order by r.created_at, r.id
limit @max_rows;

-- name: PendingCash :many
select c.id from cash_movements c
where c.business_id = @business_id and c.created_at >= @since and c.kind in ('pay_in', 'pay_out') and c.amount > 0
  and not exists (select 1 from accounting_entries e where e.business_id = c.business_id
                  and e.source_type = 'cash_movement' and e.source_id = c.id and e.kind = 'post')
order by c.created_at, c.id
limit @max_rows;

-- name: PendingShifts :many
select s.id from shifts s
where s.business_id = @business_id and s.status = 'closed' and s.closed_at >= @since and coalesce(s.variance, 0) <> 0
  and not exists (select 1 from accounting_entries e where e.business_id = s.business_id
                  and e.source_type = 'shift_close' and e.source_id = s.id and e.kind = 'post')
order by s.closed_at, s.id
limit @max_rows;

-- name: PendingReceivablePayments :many
select p.id from payments p
where p.business_id = @business_id and p.receivable_id is not null and p.status = 'captured' and p.created_at >= @since
  and not exists (select 1 from accounting_entries e where e.business_id = p.business_id
                  and e.source_type = 'receivable_payment' and e.source_id = p.id and e.kind = 'post')
order by p.created_at, p.id
limit @max_rows;

-- name: PendingWriteOffs :many
select r.id from receivables r
where r.business_id = @business_id and r.status = 'written_off' and r.written_off_at >= @since
  and not exists (select 1 from accounting_entries e where e.business_id = r.business_id
                  and e.source_type = 'receivable_writeoff' and e.source_id = r.id and e.kind = 'post')
order by r.written_off_at, r.id
limit @max_rows;

-- name: PendingLatePayments :many
-- Payments of an order whose sale entry exists but that no entry holds (taken after it was journaled).
select p.id from payments p
where p.business_id = @business_id and p.order_id is not null and p.status = 'captured' and p.created_at >= @since
  and exists (select 1 from accounting_entries e where e.business_id = p.business_id
              and e.source_type = 'order' and e.source_id = p.order_id and e.kind = 'post')
  and not exists (select 1 from accounting_payment_marks k where k.business_id = p.business_id and k.payment_id = p.id)
order by p.created_at, p.id
limit @max_rows;

-- name: PendingReceipts :many
select r.id from purchase_receipts r
where r.business_id = @business_id and r.received_at >= @since and r.total > 0
  and not exists (select 1 from accounting_entries e where e.business_id = r.business_id
                  and e.source_type = 'purchase_receipt' and e.source_id = r.id and e.kind = 'post')
order by r.received_at, r.id
limit @max_rows;

-- name: PendingSupplierPayments :many
select p.id from supplier_payments p
where p.business_id = @business_id and p.paid_at >= @since
  and not exists (select 1 from accounting_entries e where e.business_id = p.business_id
                  and e.source_type = 'supplier_payment' and e.source_id = p.id and e.kind = 'post')
order by p.paid_at, p.id
limit @max_rows;

-- name: JournalEntries :many
-- Entries of a day range, newest first. account_id keeps the entries that touch the account.
select e.id, e.outlet_id, e.entry_date, e.occurred_at, e.source_type, e.source_id, e.kind, e.reverses_entry_id, e.memo
from accounting_entries e
where e.business_id = @business_id
  and e.entry_date >= @from_date and e.entry_date <= @to_date
  and (sqlc.narg(outlet_id)::uuid is null or e.outlet_id = sqlc.narg(outlet_id)::uuid)
  and (sqlc.narg(source_type)::text is null or e.source_type = sqlc.narg(source_type)::text)
  and (sqlc.narg(account_id)::uuid is null or exists (
        select 1 from accounting_lines l where l.business_id = e.business_id and l.entry_id = e.id and l.account_id = sqlc.narg(account_id)::uuid))
order by e.entry_date desc, e.occurred_at desc, e.id desc
limit @max_rows offset @skip_rows;

-- name: JournalCount :one
select count(*)::bigint as n
from accounting_entries e
where e.business_id = @business_id
  and e.entry_date >= @from_date and e.entry_date <= @to_date
  and (sqlc.narg(outlet_id)::uuid is null or e.outlet_id = sqlc.narg(outlet_id)::uuid)
  and (sqlc.narg(source_type)::text is null or e.source_type = sqlc.narg(source_type)::text)
  and (sqlc.narg(account_id)::uuid is null or exists (
        select 1 from accounting_lines l where l.business_id = e.business_id and l.entry_id = e.id and l.account_id = sqlc.narg(account_id)::uuid));

-- name: LinesOfEntries :many
select l.entry_id, l.line_no, l.account_id, a.code as account_code, a.name as account_name, l.debit, l.credit, l.memo
from accounting_lines l
join accounting_accounts a on a.business_id = l.business_id and a.id = l.account_id
where l.business_id = @business_id and l.entry_id = any(@entry_ids::uuid[])
order by l.entry_id, l.line_no;

-- name: LedgerOpening :one
select coalesce(sum(l.debit), 0)::bigint as debit, coalesce(sum(l.credit), 0)::bigint as credit
from accounting_lines l
join accounting_entries e on e.business_id = l.business_id and e.id = l.entry_id
where l.business_id = @business_id and l.account_id = @account_id and e.entry_date < @from_date
  and (sqlc.narg(outlet_id)::uuid is null or e.outlet_id = sqlc.narg(outlet_id)::uuid);

-- name: LedgerLines :many
-- Lines of one account in the range, oldest first, with the running net (debit minus credit) of the
-- range so far; the caller adds the opening balance.
select * from (
    select e.id as entry_id, e.entry_date, e.occurred_at, e.source_type, e.kind, e.memo as entry_memo,
           l.line_no, l.debit, l.credit, l.memo as line_memo,
           sum(l.debit - l.credit) over (order by e.entry_date, e.occurred_at, e.id, l.line_no)::bigint as running
    from accounting_lines l
    join accounting_entries e on e.business_id = l.business_id and e.id = l.entry_id
    where l.business_id = @business_id and l.account_id = @account_id
      and e.entry_date >= @from_date and e.entry_date <= @to_date
      and (sqlc.narg(outlet_id)::uuid is null or e.outlet_id = sqlc.narg(outlet_id)::uuid)
) x
order by entry_date, occurred_at, entry_id, line_no
limit @max_rows offset @skip_rows;

-- name: LedgerLineCount :one
select count(*)::bigint as n
from accounting_lines l
join accounting_entries e on e.business_id = l.business_id and e.id = l.entry_id
where l.business_id = @business_id and l.account_id = @account_id
  and e.entry_date >= @from_date and e.entry_date <= @to_date
  and (sqlc.narg(outlet_id)::uuid is null or e.outlet_id = sqlc.narg(outlet_id)::uuid);

-- name: AccountTotals :many
-- Debit and credit per account for entries dated in [from_date, to_date] (either bound may be null),
-- every account listed even without activity.
select a.id, a.code, a.name, a.type, a.system_key, a.archived_at,
       coalesce(sum(l.debit), 0)::bigint as debit, coalesce(sum(l.credit), 0)::bigint as credit
from accounting_accounts a
left join (
    accounting_lines l join accounting_entries e on e.business_id = l.business_id and e.id = l.entry_id
        and (sqlc.narg(from_date)::date is null or e.entry_date >= sqlc.narg(from_date)::date)
        and (sqlc.narg(to_date)::date is null or e.entry_date <= sqlc.narg(to_date)::date)
        and (sqlc.narg(outlet_id)::uuid is null or e.outlet_id = sqlc.narg(outlet_id)::uuid)
) on l.business_id = a.business_id and l.account_id = a.id
where a.business_id = @business_id
group by a.id, a.code, a.name, a.type, a.system_key, a.archived_at
order by a.code, a.id;

-- name: EntryCountSince :one
select count(*)::bigint as n from accounting_entries where business_id = @business_id;

-- name: LockEntryForReversal :exec
-- Serialises two reversals of one entry (a person and an event, or two events): the second waits, then
-- sees the first one's reversal.
select pg_advisory_xact_lock(hashtextextended(@key::text, 0));

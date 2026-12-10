-- Billing (docs/specs/billing.md). Business tables run inside tenant.Tx; the plan and price catalogues
-- are global, read only for pos_app.

-- name: ListPlans :many
select key, name, price_per_outlet, max_outlets, max_users, max_devices_per_outlet, report_months, trial_days
from billing_plans
order by key;

-- name: ListModulePrices :many
select module_key, price, trial_days from billing_module_prices order by module_key;

-- name: ListBundles :many
-- Subscription bundles (PAR-23): global, filled by the platform admin. A null discount means not set.
select months, discount_bps from billing_bundles order by months;

-- name: GetModulePrice :one
select module_key, price, trial_days from billing_module_prices where module_key = @module_key;

-- name: GetSubscription :one
select business_id, plan, trial_ends_at, trial_used, paid_until, outlets_billed
from billing_subscriptions where business_id = @business_id;

-- name: GetSubscriptionForUpdate :one
select business_id, plan, trial_ends_at, trial_used, paid_until, outlets_billed
from billing_subscriptions where business_id = @business_id for update;

-- name: UpsertSubscription :exec
insert into billing_subscriptions (business_id, plan, trial_ends_at, trial_used, paid_until, outlets_billed)
values (@business_id, @plan, @trial_ends_at, @trial_used, @paid_until, @outlets_billed)
on conflict (business_id) do update
   set plan = excluded.plan,
       trial_ends_at = excluded.trial_ends_at,
       trial_used = excluded.trial_used,
       paid_until = excluded.paid_until,
       outlets_billed = excluded.outlets_billed,
       updated_at = now();

-- name: GetBusinessPlan :one
select plan from businesses where id = @business_id and deleted_at is null;

-- name: SetBusinessPlan :exec
update businesses set plan = @plan where id = @business_id and plan <> @plan;

-- name: CountActiveOutlets :one
select count(*)::int from outlets where business_id = @business_id and archived_at is null;

-- name: CountActiveUsers :one
select count(*)::int from memberships where business_id = @business_id and status = 'active';

-- name: CountCashierDevices :one
select count(*)::int from devices
where business_id = @business_id and outlet_id = @outlet_id and role = 'cashier' and revoked_at is null;

-- name: MaxCashierDevicesPerOutlet :one
select coalesce(max(n), 0)::int from (
    select count(*) as n from devices
    where business_id = @business_id and role = 'cashier' and revoked_at is null
    group by outlet_id
) t;

-- name: InsertInvoice :one
insert into billing_invoices (id, business_id, number, kind, subject, outlets, unit_price, amount, provider, provider_ref, issued_at)
values (@id, @business_id, @number, @kind, @subject, @outlets, @unit_price, @amount, @provider, @provider_ref, @issued_at)
on conflict do nothing
returning id;

-- name: GetOpenInvoice :one
select id, business_id, number, kind, subject, outlets, unit_price, amount, status, provider, provider_ref, issued_at, paid_at, voided_at
from billing_invoices
where business_id = @business_id and kind = @kind and subject = @subject and status = 'issued';

-- name: GetInvoice :one
select id, business_id, number, kind, subject, outlets, unit_price, amount, status, provider, provider_ref, issued_at, paid_at, voided_at
from billing_invoices where business_id = @business_id and id = @id;

-- name: GetInvoiceForUpdate :one
select id, business_id, number, kind, subject, outlets, unit_price, amount, status, provider, provider_ref, issued_at, paid_at, voided_at
from billing_invoices where business_id = @business_id and id = @id for update;

-- name: GetInvoiceByRefForUpdate :one
select id, business_id, number, kind, subject, outlets, unit_price, amount, status, provider, provider_ref, issued_at, paid_at, voided_at
from billing_invoices where business_id = @business_id and provider = @provider and provider_ref = @provider_ref for update;

-- name: ListInvoices :many
select id, business_id, number, kind, subject, outlets, unit_price, amount, status, provider, provider_ref, issued_at, paid_at, voided_at
from billing_invoices where business_id = @business_id
order by issued_at desc, id desc
limit @max_rows;

-- name: MarkInvoicePaid :exec
update billing_invoices set status = 'paid', paid_at = @paid_at where business_id = @business_id and id = @id and status = 'issued';

-- name: VoidInvoice :exec
update billing_invoices set status = 'void', voided_at = @voided_at where business_id = @business_id and id = @id and status = 'issued';

-- name: InsertInvoicePayment :exec
insert into billing_invoice_payments (id, business_id, invoice_id, provider, provider_event_id, amount, paid_at, period_start, period_end)
values (@id, @business_id, @invoice_id, @provider, @provider_event_id, @amount, @paid_at, @period_start, @period_end);

-- name: InvoiceBusiness :one
-- The webhook knows only the provider reference: this SECURITY DEFINER function (0033_billing.sql)
-- names the business of that one invoice, nothing else. Runs in GlobalTx.
select coalesce(billing_invoice_business(@provider::text, @provider_ref::text), '00000000-0000-0000-0000-000000000000'::uuid)::uuid as business_id;

-- name: InsertAuditLog :exec
insert into audit_log (business_id, actor_membership_id, actor_user_id, action, target_type, target_id, data)
values (@business_id, @actor_membership_id, @actor_user_id, @action, @target_type, @target_id, @data);

-- name: GetModulePaidUntil :one
-- The end of the paid period of a module, to extend it from there (the platform domain owns the row).
select paid_until from business_modules where business_id = @business_id and module_key = @module_key;

-- name: InsertUnmatchedPayment :execrows
-- A signed paid notice that could not be applied (void or already-paid invoice, or another amount). One row per
-- provider event: a repeat inserts nothing.
insert into billing_unmatched_payments (id, business_id, invoice_id, provider, provider_event_id, provider_ref, amount, invoice_amount, reason, paid_at)
values (@id, @business_id, @invoice_id, @provider, @provider_event_id, @provider_ref, @amount, @invoice_amount, @reason, @paid_at)
on conflict (provider, provider_event_id) do nothing;

-- name: PaymentEventExists :one
select exists (select 1 from billing_invoice_payments where provider = @provider and provider_event_id = @provider_event_id) as found;

-- name: ListUnmatchedPayments :many
select u.id, u.invoice_id, i.number, u.provider_event_id, u.amount, u.invoice_amount, u.reason, u.paid_at, u.created_at
from billing_unmatched_payments u
join billing_invoices i on i.business_id = u.business_id and i.id = u.invoice_id
where u.business_id = @business_id
order by u.created_at desc, u.id desc
limit @max_rows;

-- name: LockBusiness :exec
-- Serialises the limit checks of one business (users, devices), as the outlet limit does.
select id from businesses where id = @business_id for update;

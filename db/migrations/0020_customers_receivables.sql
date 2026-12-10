-- 0020: customers from the cashier and kasbon (CORE-30, CORE-20, docs/specs/customers.md).
-- Expand only: new columns, indexes, a guard trigger, and the "receivable" payment method.
-- Not mirrored in docs/architecture/schema.sql (which stays equal to 0001 + 0002), like 0003 onwards.

-- 1. Customers are written by devices offline (customer.upsert) and by the admin. Conflicts are
--    settled column by column, latest change wins (offline-sync.md section 5): field_at keeps the
--    time of the change each column holds now ({"name": "...", "phone": "...", "note": "..."}).
--    A phone that another customer already has is not stored; it waits in phone_conflict for the
--    admin (the phone stays unique per business, invariant 1).
alter table customers add column updated_at timestamptz not null default now();
alter table customers add column field_at jsonb not null default '{}';
alter table customers add column phone_conflict text;
create index customers_name on customers (business_id, lower(name));
create index customers_phone_conflict on customers (business_id) where phone_conflict is not null;

-- Customers are archived, never deleted (data-model.md: master data uses archived_at).
create trigger customers_no_delete before delete on customers
    for each row execute function forbid_change();

-- 2. Receivables (kasbon). One per sale paid with the receivable method; its id is the id of that
--    payment. Repayments are payments rows with receivable_id (never deleted, 0002); paid_amount is
--    their running sum, capped at amount. A receivable is never deleted and its facts never change:
--    paid_amount only grows, and status leaves open once (to paid or written_off) and stays there.
alter table receivables add column written_off_amount bigint check (written_off_amount >= 0);
alter table receivables add column written_off_at timestamptz;
alter table receivables add column over_limit boolean not null default false;
alter table receivables add column updated_at timestamptz not null default now();
create index receivables_customer on receivables (business_id, customer_id, created_at);
create index payments_receivable on payments (business_id, receivable_id) where receivable_id is not null;

create or replace function receivables_guard() returns trigger
    language plpgsql
    as $$
    begin
        if tg_op = 'DELETE' then
            raise exception 'receivables rows are never deleted' using errcode = 'P0001';
        end if;
        if new.id <> old.id or new.business_id <> old.business_id or new.customer_id <> old.customer_id
           or new.order_id <> old.order_id or new.amount <> old.amount or new.due_date <> old.due_date
           or new.created_by <> old.created_by or new.created_at <> old.created_at
           or new.approved_by is distinct from old.approved_by or new.over_limit <> old.over_limit
           or new.paid_amount < old.paid_amount
           or (old.status <> 'open' and new.status <> old.status)
           or (old.status = 'written_off' and (new.written_off_by is distinct from old.written_off_by
               or new.written_off_reason is distinct from old.written_off_reason
               or new.written_off_amount is distinct from old.written_off_amount
               or new.written_off_at is distinct from old.written_off_at)) then
            raise exception 'a receivable only grows its paid amount and closes once' using errcode = 'P0001';
        end if;
        return new;
    end
    $$;

create trigger receivables_guard
    before update or delete on receivables
    for each row execute function receivables_guard();

-- 3. The receivable payment method ("Kasbon"), now that its flow exists (CORE-18 rule 1, CORE-20).
--    New businesses get it from the trigger of 0013; existing ones are backfilled, last in their
--    order, and their tablets told through change_log.
create or replace function default_payment_methods() returns trigger
    language plpgsql
    as $$
    begin
        insert into payment_methods (business_id, code, name, kind, enabled, sort) values
            (new.business_id, 'cash', 'Tunai', 'cash', true, 0),
            (new.business_id, 'card', 'Kartu (EDC)', 'manual', true, 1),
            (new.business_id, 'transfer', 'Transfer', 'manual', true, 2),
            (new.business_id, 'receivable', 'Kasbon', 'receivable', true, 3)
        on conflict (business_id, code) do nothing;
        return null;
    end
    $$;

-- Row level security is forced even for the owner; it is lifted for these statements only, inside
-- this migration's transaction (as in 0013).
alter table business_settings no force row level security;
alter table payment_methods no force row level security;
alter table customers no force row level security;
alter table receivables no force row level security;
alter table change_log no force row level security;

insert into payment_methods (business_id, code, name, kind, enabled, sort)
select s.business_id, 'receivable', 'Kasbon', 'receivable', true,
       coalesce((select max(pm.sort) + 1 from payment_methods pm where pm.business_id = s.business_id), 3)
from business_settings s
on conflict (business_id, code) do nothing;

insert into change_log (business_id, outlet_id, entity, entity_id, op)
select pm.business_id, null, 'payment_method', pm.id, 'upsert'
from payment_methods pm
where pm.code = 'receivable'
order by pm.business_id;

-- Customers and open receivables that exist already reach tablets that pull (entities customer and
-- receivable, business scope).
insert into change_log (business_id, outlet_id, entity, entity_id, op)
select c.business_id, null, 'customer', c.id, 'upsert'
from customers c
where c.archived_at is null
order by c.business_id, c.id;

insert into change_log (business_id, outlet_id, entity, entity_id, op)
select r.business_id, null, 'receivable', r.id, 'upsert'
from receivables r
where r.status = 'open'
order by r.business_id, r.id;

alter table business_settings force row level security;
alter table payment_methods force row level security;
alter table customers force row level security;
alter table receivables force row level security;
alter table change_log force row level security;

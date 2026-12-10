-- Discounts stored from the push (CORE-12) and manual payment methods per business (CORE-18, CORE-19).
-- Design: docs/specs/sales.md (order.complete) and docs/specs/payments.md (CORE-18).
-- Not mirrored in docs/architecture/schema.sql (which stays equal to 0001 + 0002), like 0003 to 0012.

-- 1. Payment methods get an id: the entity id a tablet receives them under (entity "payment_method").
--    The code stays the key that payments.method_code refers to.
alter table payment_methods add column id uuid not null default uuidv7();
alter table payment_methods add constraint payment_methods_business_id_key unique (business_id, id);
alter table payment_methods add column updated_at timestamptz not null default now();
create index payment_methods_sort on payment_methods (business_id, sort, code);

-- Every business starts with the methods of CORE-18 rule 1 plus cash. QRIS and receivable are added
-- when those flows exist (CORE-17, CORE-21). The trigger runs with the writer's rights, so RLS keeps
-- the rows in the business being created.
create or replace function default_payment_methods() returns trigger
    language plpgsql
    as $$
    begin
        insert into payment_methods (business_id, code, name, kind, enabled, sort) values
            (new.business_id, 'cash', 'Tunai', 'cash', true, 0),
            (new.business_id, 'card', 'Kartu (EDC)', 'manual', true, 1),
            (new.business_id, 'transfer', 'Transfer', 'manual', true, 2)
        on conflict (business_id, code) do nothing;
        return null;
    end
    $$;

create trigger business_settings_payment_methods
    after insert on business_settings
    for each row execute function default_payment_methods();

-- Backfill the businesses that exist, and tell their tablets (change_log) so a device that was
-- set up before this release receives the methods on its next pull. Row level security is forced
-- even for the owner; it is lifted for these statements only, inside this migration's transaction.
alter table business_settings no force row level security;
alter table payment_methods no force row level security;
alter table change_log no force row level security;

insert into payment_methods (business_id, code, name, kind, enabled, sort)
select s.business_id, m.code, m.name, m.kind, true, m.sort
from business_settings s
cross join (values ('cash', 'Tunai', 'cash', 0), ('card', 'Kartu (EDC)', 'manual', 1),
                   ('transfer', 'Transfer', 'manual', 2)) as m (code, name, kind, sort)
on conflict (business_id, code) do nothing;

insert into change_log (business_id, outlet_id, entity, entity_id, op)
select pm.business_id, null, 'payment_method', pm.id, 'upsert'
from payment_methods pm
order by pm.business_id, pm.sort, pm.code;

alter table business_settings force row level security;
alter table payment_methods force row level security;
alter table change_log force row level security;

-- 2. Discounts: the approval that allowed one above the limit (table approvals, 0014 applies after
--    this file, so no foreign key here), and the reading by order. Rows are never deleted (ADR-0007).
alter table order_discounts add column approval_id uuid;
create index order_discounts_order on order_discounts (business_id, order_id);

create trigger order_discounts_no_delete before delete on order_discounts
    for each row execute function forbid_change();

-- 3. A payment may carry a reference (card slip, transfer note): CORE-18 rule 2. The column exists
--    since 0001; only its length is bounded here.
alter table payments add constraint payments_reference_len check (reference is null or char_length(reference) <= 100);

-- Fixes to 0013 and 0014 (merged migrations are never edited, so they land here).
-- Not mirrored in docs/architecture/schema.sql (which stays equal to 0001 + 0002), like 0003 to 0016.
-- Every statement is safe to run twice: the test runs the file again to prove it.

-- 1. The backfill of membership_rights_history in 0014 ran while row level security was forced on
--    memberships, membership_outlets, audit_log and membership_rights_history. A superuser owner
--    ignores RLS, so local and CI databases got their rows; a table owner that is not a superuser
--    (a managed Postgres) saw no member and inserted nothing. Run it again for the members that have
--    no history row yet, with RLS lifted for these statements only (same pattern as 0013), and put
--    FORCE back afterwards in the same transaction.
alter table memberships no force row level security;
alter table membership_outlets no force row level security;
alter table audit_log no force row level security;
alter table membership_rights_history no force row level security;

insert into membership_rights_history (business_id, membership_id, valid_from, role, status, permissions_add,
                                       permissions_remove, discount_limit_bp, all_outlets, outlet_ids)
select m.business_id, m.id,
       greatest(m.created_at, coalesce((select max(a.created_at) from audit_log a
                                        where a.business_id = m.business_id and a.target_type = 'membership'
                                          and a.target_id = m.id), m.created_at)),
       m.role, m.status, m.permissions_add, m.permissions_remove, m.discount_limit_bp, m.all_outlets,
       coalesce((select array_agg(mo.outlet_id order by mo.outlet_id) from membership_outlets mo
                 where mo.business_id = m.business_id and mo.membership_id = m.id), '{}')
from memberships m
where not exists (select 1 from membership_rights_history h
                  where h.business_id = m.business_id and h.membership_id = m.id);

alter table memberships force row level security;
alter table membership_outlets force row level security;
alter table audit_log force row level security;
alter table membership_rights_history force row level security;

-- 2. The rights-history trigger of membership_outlets fired on insert and delete only, so an update
--    that moved a grant to another outlet left the history behind. It fires on update too now; an
--    update that moves the row to another membership snapshots both.
create or replace function membership_outlets_rights_changed() returns trigger
    language plpgsql
    as $$
    begin
        if tg_op = 'DELETE' then
            perform snapshot_membership_rights(old.business_id, old.membership_id);
        else
            perform snapshot_membership_rights(new.business_id, new.membership_id);
            if tg_op = 'UPDATE' and (old.business_id, old.membership_id) is distinct from (new.business_id, new.membership_id) then
                perform snapshot_membership_rights(old.business_id, old.membership_id);
            end if;
        end if;
        return null;
    end
    $$;

create or replace trigger membership_outlets_rights_history
    after insert or update or delete on membership_outlets
    for each row execute function membership_outlets_rights_changed();

-- 3. order_discounts.approval_id (0013) could not refer to approvals, which 0014 created after it.
--    The sales domain writes the approval row (staff api Require) before the discount in the same
--    transaction, and the id it stores is that row's id, so the composite key holds for new rows.
--    It is added NOT VALID (new rows are checked at once) and validated only when no existing row
--    points at a missing approval; otherwise it stays NOT VALID and the migration says so, so a
--    deploy never fails on old data (validate it later, after looking at those rows).
do $$
declare
    orphans bigint;
begin
    if not exists (select 1 from pg_constraint
                   where conname = 'order_discounts_approval_fkey' and conrelid = 'order_discounts'::regclass) then
        alter table order_discounts add constraint order_discounts_approval_fkey
            foreign key (business_id, approval_id) references approvals (business_id, id) not valid;
    end if;

    alter table order_discounts no force row level security;
    alter table approvals no force row level security;
    select count(*) into orphans
    from order_discounts d
    where d.approval_id is not null
      and not exists (select 1 from approvals a where a.business_id = d.business_id and a.id = d.approval_id);
    alter table order_discounts force row level security;
    alter table approvals force row level security;

    if orphans = 0 then
        alter table order_discounts validate constraint order_discounts_approval_fkey;
    else
        raise warning 'order_discounts_approval_fkey left NOT VALID: % discount(s) name an approval that does not exist', orphans;
    end if;
end
$$;

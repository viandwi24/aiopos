-- Supervisor approval on the device (CORE-07, US-043). Design: docs/specs/staff.md (CORE-07,
-- "Kontrak persetujuan") and docs/architecture/auth-and-roles.md section 5.
-- Not mirrored in docs/architecture/schema.sql (which stays equal to 0001 + 0002), like 0003 to 0012.

-- 1. What a member could do, over time. The server checks that an approver held the right at the
--    moment of the approval, which may be hours before the mutation arrives (offline). A trigger
--    appends the state of the membership after every change, whoever writes it (staff admin,
--    business creation, account flows), so no writer can forget it.
create table membership_rights_history (
    seq                 bigserial primary key,
    business_id         uuid not null references businesses (id),
    membership_id       uuid not null,
    valid_from          timestamptz not null default now(),
    role                text not null,
    status              text not null,
    permissions_add     text[] not null default '{}',
    permissions_remove  text[] not null default '{}',
    discount_limit_bp   integer not null,
    all_outlets         boolean not null,
    outlet_ids          uuid[] not null default '{}',
    unique (business_id, seq),
    foreign key (business_id, membership_id) references memberships (business_id, id)
);
create index membership_rights_history_at
    on membership_rights_history (business_id, membership_id, valid_from desc, seq desc);

alter table membership_rights_history enable row level security;
alter table membership_rights_history force row level security;
create policy tenant_isolation on membership_rights_history
    using (business_id = app_business_id())
    with check (business_id = app_business_id());

create trigger membership_rights_history_append_only
    before update or delete on membership_rights_history
    for each row execute function forbid_change();

-- The snapshot of one membership as it is now (inside the writing transaction). It runs with the
-- rights of the writer, so RLS applies: the row lands in the writer's business only.
create or replace function snapshot_membership_rights(p_business uuid, p_membership uuid) returns void
    language sql
    as $$
    insert into membership_rights_history (business_id, membership_id, role, status, permissions_add,
                                           permissions_remove, discount_limit_bp, all_outlets, outlet_ids)
    select m.business_id, m.id, m.role, m.status, m.permissions_add, m.permissions_remove, m.discount_limit_bp,
           m.all_outlets,
           coalesce((select array_agg(mo.outlet_id order by mo.outlet_id) from membership_outlets mo
                     where mo.business_id = m.business_id and mo.membership_id = m.id), '{}')
    from memberships m
    where m.business_id = p_business and m.id = p_membership
    $$;

create or replace function memberships_rights_changed() returns trigger
    language plpgsql
    as $$
    begin
        if tg_op = 'INSERT' or new.role is distinct from old.role or new.status is distinct from old.status
           or new.permissions_add is distinct from old.permissions_add
           or new.permissions_remove is distinct from old.permissions_remove
           or new.discount_limit_bp is distinct from old.discount_limit_bp
           or new.all_outlets is distinct from old.all_outlets then
            perform snapshot_membership_rights(new.business_id, new.id);
        end if;
        return null;
    end
    $$;

create trigger memberships_rights_history
    after insert or update on memberships
    for each row execute function memberships_rights_changed();

create or replace function membership_outlets_rights_changed() returns trigger
    language plpgsql
    as $$
    begin
        if tg_op = 'DELETE' then
            perform snapshot_membership_rights(old.business_id, old.membership_id);
        else
            perform snapshot_membership_rights(new.business_id, new.membership_id);
        end if;
        return null;
    end
    $$;

create trigger membership_outlets_rights_history
    after insert or delete on membership_outlets
    for each row execute function membership_outlets_rights_changed();

-- Backfill: the state of every existing member, valid since its last recorded change (or its
-- creation). Before that moment the server knows no history and falls back to the older rule
-- (accept for review when the staff record changed after the approval).
insert into membership_rights_history (business_id, membership_id, valid_from, role, status, permissions_add,
                                       permissions_remove, discount_limit_bp, all_outlets, outlet_ids)
select m.business_id, m.id,
       greatest(m.created_at, coalesce((select max(a.created_at) from audit_log a
                                        where a.business_id = m.business_id and a.target_type = 'membership'
                                          and a.target_id = m.id), m.created_at)),
       m.role, m.status, m.permissions_add, m.permissions_remove, m.discount_limit_bp, m.all_outlets,
       coalesce((select array_agg(mo.outlet_id order by mo.outlet_id) from membership_outlets mo
                 where mo.business_id = m.business_id and mo.membership_id = m.id), '{}')
from memberships m;

-- 2. Every approval the server accepted: who approved which action for whom, and when. One row per
--    approval id, so one approval serves one action (CORE-07 rule 2). Append only.
create table approvals (
    id              uuid not null,
    business_id     uuid not null references businesses (id),
    outlet_id       uuid not null,
    device_id       uuid not null,
    permission      text not null,
    target_type     text not null,
    target_id       uuid,
    actor_id        uuid not null,
    approver_id     uuid not null,
    approved_at     timestamptz not null,
    mutation_id     uuid not null,
    mutation_type   text not null,
    review_code     text,
    recorded_at     timestamptz not null default now(),
    primary key (business_id, id),
    foreign key (business_id, outlet_id) references outlets (business_id, id),
    foreign key (business_id, device_id) references devices (business_id, id),
    foreign key (business_id, actor_id) references memberships (business_id, id),
    foreign key (business_id, approver_id) references memberships (business_id, id)
);
create index approvals_target on approvals (business_id, target_id) where target_id is not null;
create index approvals_approver on approvals (business_id, approver_id, approved_at desc);

alter table approvals enable row level security;
alter table approvals force row level security;
create policy tenant_isolation on approvals
    using (business_id = app_business_id())
    with check (business_id = app_business_id());

create trigger approvals_append_only
    before update or delete on approvals
    for each row execute function forbid_change();

-- 3. A held mutation (revoked device, #72) keeps its approvals until the owner decides.
alter table sync_held_mutations add column approvals jsonb;

-- 4. Owner views of shifts and of the transaction history (US-093, US-102) list newest first.
create index shifts_outlet_opened on shifts (business_id, outlet_id, opened_at desc);

-- Supervisor approval (CORE-07, docs/specs/staff.md). Called inside the tenant transaction of a
-- sync mutation; business_id is still passed and must equal the transaction's.

-- name: ApproverNow :one
-- The member who approved, as they are now, and whether they may work in the outlet of the device.
select m.id, m.role, m.status, m.permissions_add, m.permissions_remove, m.discount_limit_bp, m.created_at,
       (m.all_outlets or exists (
            select 1 from membership_outlets mo
            where mo.business_id = m.business_id and mo.membership_id = m.id and mo.outlet_id = @outlet_id)) as outlet_ok
from memberships m
where m.business_id = @business_id and m.id = @id;

-- name: RightsAt :one
-- What the member could do at a moment: the last snapshot taken at or before it (0014).
select h.role, h.status, h.permissions_add, h.permissions_remove, h.discount_limit_bp,
       (h.all_outlets or @outlet_id::uuid = any(h.outlet_ids))::boolean as outlet_ok
from membership_rights_history h
where h.business_id = @business_id and h.membership_id = @membership_id and h.valid_from <= @at
order by h.valid_from desc, h.seq desc
limit 1;

-- name: StaffChangedSince :one
-- Whether the staff record was changed after a moment (fallback when no snapshot is that old).
select exists (
    select 1 from audit_log a
    where a.business_id = @business_id and a.target_type = 'membership' and a.target_id = @id
      and a.created_at > @since) as changed;

-- name: InsertApproval :execrows
-- One row per approval id; a second use of the id inserts nothing.
insert into approvals (id, business_id, outlet_id, device_id, permission, target_type, target_id, actor_id,
                       approver_id, approved_at, mutation_id, mutation_type, review_code)
values (@id, @business_id, @outlet_id, @device_id, @permission, @target_type, @target_id, @actor_id,
        @approver_id, @approved_at, @mutation_id, @mutation_type, @review_code)
on conflict do nothing;

-- name: GetApproval :one
select id, permission, target_type, target_id, actor_id, approver_id, mutation_id
from approvals
where business_id = @business_id and id = @id;

-- name: InsertApprovalAudit :exec
insert into audit_log (business_id, actor_membership_id, approved_by, device_id, action, target_type, target_id, data)
values (@business_id, @actor_membership_id, @approved_by, @device_id, 'approval.granted', @target_type, @target_id, @data);

-- name: GetOwnDiscountLimit :one
-- The discount ceiling of the member who is changing staff: a manager hands out no more than theirs.
select discount_limit_bp from memberships where business_id = @business_id and id = @id;

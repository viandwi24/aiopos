// Supervisor approval on this device (CORE-07, docs/architecture/auth-and-roles.md section 5). A person who has
// the permission enters their PIN here; the PIN is checked against the local hash, the same way as signing in,
// and with the same wrong-PIN lock. The result is a grant that is good for one action for 60 seconds. The action
// turns it into an `approvals` entry of its mutation envelope, with its own target id. The PIN never leaves.

import type { Approval } from "@pos/sync";
import { activeStaff, type StaffRow } from "./staff";

/** auth-and-roles section 5 rule 3: the device keeps the approval for 60 seconds. */
export const APPROVAL_TTL_MS = 60_000;

/** Permissions the cashier asks a supervisor for (apps/api platform/auth/permission.go). */
export const APPROVAL_PERM = {
  discount: "order.discount",
  payOut: "cash.pay_out",
} as const;

export interface ApprovalNeed {
  permission: string;
  /** For a discount above the giver's limit: the approver's own limit must reach this (basis points). */
  minDiscountBp?: number;
  /** The person asking. They cannot approve for themselves (they would not be asking if they could). */
  actorId: string;
}

/** What a correct PIN of an allowed person gives: one action, within `APPROVAL_TTL_MS`. */
export interface ApprovalGrant {
  permission: string;
  approver_id: string;
  approver_name: string;
  /** Device time of the PIN (ISO). The server checks the approver's rights at this moment. */
  approved_at: string;
  /** The approver's discount limit when approving (for discounts). */
  approver_limit_bp: number;
}

/** Whether this staff row may approve `need`: active, not the actor, holds the permission (and the limit). */
export function mayApprove(row: StaffRow, need: ApprovalNeed): boolean {
  if (row.archived_at || row.pin_hash === "" || row.id === need.actorId) return false;
  if (!Array.isArray(row.permissions) || !row.permissions.includes(need.permission)) return false;
  if (need.minDiscountBp !== undefined && (row.discount_limit_bp ?? 0) < need.minDiscountBp) return false;
  return true;
}

/** People offered on the approval PIN screen, by name. */
export function approvers(rows: ReadonlyArray<StaffRow>, need: ApprovalNeed): StaffRow[] {
  return activeStaff(rows).filter((r) => mayApprove(r, need));
}

/** True while the grant may still be used: not older than 60 s (and not from the future by more than that). */
export function isFresh(grant: Pick<ApprovalGrant, "approved_at">, now: Date): boolean {
  const at = Date.parse(grant.approved_at);
  if (!Number.isFinite(at)) return false;
  const age = now.getTime() - at;
  return age <= APPROVAL_TTL_MS && age >= -APPROVAL_TTL_MS;
}

/** The envelope entry for one action (`target_id` = the discount id, cash movement id, ...). */
export function toApproval(grant: ApprovalGrant, targetId: string, id: string): Approval {
  return {
    id,
    permission: grant.permission,
    approver_id: grant.approver_id,
    approved_at: grant.approved_at,
    target_id: targetId,
  };
}

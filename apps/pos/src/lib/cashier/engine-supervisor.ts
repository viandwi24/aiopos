// Supervisor approvals (CORE-07), discounts (CORE-12), the shift note (CORE-27 rule 3) and the local history
// (CORE-34) of the cashier engine. Functions over the engine context; CashierEngine exposes them as methods.

import {
  APPROVAL_PERM,
  type ApprovalGrant,
  type ApprovalNeed,
  approvers,
  isFresh,
  mayApprove,
  toApproval,
} from "./approval";
import { setLineDiscount, setOrderDiscount } from "./cart";
import { checkClose } from "./cash";
import {
  checkDiscount,
  type DiscountInput,
  type DiscountTarget,
  discountBase,
  hasModulePrefix,
  requiredBp,
  withinLimit,
} from "./discounts";
import type { ApproveResult, DiscountResult, EngineCtx } from "./engine-state";
import { type HistoryEntry, toHistoryEntry } from "./history";
import type { NoteRequest } from "./repository";
import type { StaffChoice } from "./staff";
import type { CartDiscount } from "./types";

/** Note requests for shifts this person closed (only the closer may send `shift.note`). */
export async function ownNoteRequests(ctx: EngineCtx, membershipId: string): Promise<NoteRequest[]> {
  try {
    return (await ctx.repo.noteRequests()).filter(
      (r) => r.closed_by === null || r.closed_by === membershipId,
    );
  } catch {
    return [];
  }
}

/** The note the server asked for after a blind close (CORE-27 rule 3), sent as `shift.note`. */
export async function sendShiftNote(
  ctx: EngineCtx,
  shiftId: string,
  note: string,
): Promise<"ok" | "invalid" | "failed"> {
  const text = note.trim();
  if (text === "" || checkClose(0, text)) return "invalid";
  const session = await ctx.repo.session();
  if (!session) return "failed";
  try {
    const done = await ctx.repo.sendShiftNote(session, shiftId, text);
    ctx.set({ noteRequests: await ownNoteRequests(ctx, session.membership_id) });
    if ("error" in done) return "failed";
    ctx.drawerChanged();
    return "ok";
  } catch {
    return "failed";
  }
}

/** Sync saw a `note_required` answer: read the list again. */
export async function refreshNoteRequests(ctx: EngineCtx): Promise<void> {
  const session = await ctx.repo.session().catch(() => undefined);
  if (session) ctx.set({ noteRequests: await ownNoteRequests(ctx, session.membership_id) });
}

// --- history (CORE-34) ---

/** Paid orders of this device, newest first, at most `limit`; read from the local store, works offline. */
export async function history(ctx: EngineCtx, limit = 300): Promise<HistoryEntry[]> {
  const identity = await ctx.repo.identity();
  if (!identity) return [];
  const [orders, staff] = await Promise.all([ctx.repo.paidOrders(identity), ctx.repo.staffRows()]);
  const names: Record<string, string> = {};
  for (const r of staff) if (r.display_name) names[r.id] = r.display_name;
  return Promise.all(
    orders
      .slice(0, limit)
      .map(async (o) =>
        toHistoryEntry(o, await ctx.repo.orderLines(o), await ctx.repo.orderPayments(o), names),
      ),
  );
}

// --- supervisor approval (CORE-07) ---

/** People who may approve `need` on this device, for the approval PIN screen (never the person asking). */
export async function approvalChoices(
  ctx: EngineCtx,
  need: Omit<ApprovalNeed, "actorId">,
): Promise<StaffChoice[]> {
  const session = await ctx.repo.session();
  if (!session || !ctx.login) return [];
  const allowed = new Set(
    approvers(await ctx.repo.staffRows(), { ...need, actorId: session.membership_id }).map((r) => r.id),
  );
  return (await ctx.login.choices()).filter((c) => allowed.has(c.id));
}

/**
 * A supervisor's PIN. The PIN is checked like a sign-in (same lock after five wrong tries); the person must
 * still hold the permission (and the discount limit) on this device. The grant is good for one action, 60 s.
 */
export async function approve(
  ctx: EngineCtx,
  staffId: string,
  pin: string,
  need: Omit<ApprovalNeed, "actorId">,
): Promise<ApproveResult> {
  if (!ctx.login) return { ok: false, reason: "unavailable" };
  const session = await ctx.repo.session();
  if (!session) return { ok: false, reason: "unavailable" };
  const row = (await ctx.repo.staffRows()).find((r) => r.id === staffId);
  if (!row || !mayApprove(row, { ...need, actorId: session.membership_id }))
    return { ok: false, reason: "not_allowed" };
  const result = await ctx.login.verify(staffId, pin);
  if (!result.ok) return result;
  return {
    ok: true,
    grant: {
      permission: need.permission,
      approver_id: row.id,
      approver_name: row.display_name,
      approved_at: ctx.deps.now().toISOString(),
      approver_limit_bp: typeof row.discount_limit_bp === "number" ? row.discount_limit_bp : 0,
    },
  };
}

// --- discounts (CORE-12) ---

/**
 * A discount on a line or on the order. Within the signed-in person's limit it applies at once; above it,
 * the answer is `needs_approval` with the limit an approver needs, and the call is repeated with the grant
 * from the approval PIN (within 60 s). A reason is required whenever approval is needed (rule 4).
 */
export async function applyDiscount(
  ctx: EngineCtx,
  target: DiscountTarget,
  input: DiscountInput,
  grant?: ApprovalGrant,
  /** Set only by the module host (applyModuleDiscount): the discount is a module's own and needs no PIN here. */
  viaModule = false,
): Promise<DiscountResult> {
  if (viaModule && !hasModulePrefix(input.reason)) return { ok: false, reason: "not_allowed" };
  const cart = ctx.get().cart;
  // Also open on the tender screen while nothing is entered yet: a module's discount (promo, points) is chosen there.
  const pay = ctx.get().pay;
  const open = pay.step === "closed" || (pay.step === "cash" && pay.tenders.length === 0 && !pay.busy);
  if (!cart || !open) return { ok: false, reason: "busy" };
  const session = await ctx.repo.session();
  if (!session) return { ok: false, reason: "busy" };
  const base = discountBase(cart, target);
  const limit = await ctx.repo.discountLimit(session.membership_id);
  const within = viaModule || (base !== null && withinLimit(input, base, limit));
  const problem = checkDiscount(input, base, !within, viaModule);
  if (problem || base === null) return { ok: false, reason: problem ?? "no_line" };
  const minBp = requiredBp(input, base);
  if (!within) {
    if (!grant) return { ok: false, reason: "needs_approval", minBp };
    if (grant.permission !== APPROVAL_PERM.discount || grant.approver_id === session.membership_id)
      return { ok: false, reason: "not_allowed" };
    if (grant.approver_limit_bp < minBp) return { ok: false, reason: "not_allowed" };
    if (!isFresh(grant, ctx.deps.now())) return { ok: false, reason: "expired" };
  }
  const id = ctx.deps.id();
  const discount: CartDiscount = {
    id,
    kind: input.kind,
    value: input.value,
    reason: input.reason.trim(),
    created_by: session.membership_id,
    created_at: ctx.deps.now().toISOString(),
    approval: !within && grant ? toApproval(grant, id, ctx.deps.id()) : null,
    ...(!within && grant ? { approved_bp: grant.approver_limit_bp, approver_name: grant.approver_name } : {}),
    ...(viaModule ? { module: true as const } : {}),
  };
  ctx.edit((c) =>
    target === "order" ? setOrderDiscount(c, discount) : setLineDiscount(c, target.line, discount),
  );
  return { ok: true };
}

export function removeDiscount(ctx: EngineCtx, target: DiscountTarget): void {
  ctx.edit((c) => (target === "order" ? setOrderDiscount(c, null) : setLineDiscount(c, target.line, null)));
}

// The shift and the drawer outside a sale (CORE-25, 26, 27): open from the shift menu, cash in and out, blind close.
// Functions over the engine context; CashierEngine exposes them as methods.

import type { Row } from "@pos/sync";
import { type ApprovalGrant, isFresh } from "./approval";
import { checkClose, checkMovement, MAX_CASH, type MovementInput, PERM } from "./cash";
import type { EngineCtx } from "./engine-state";

/** True while nothing else holds the drawer: no payment running and the sale screen is up. */
export function drawerFree(ctx: EngineCtx): boolean {
  return ctx.get().status === "ready" && ctx.get().pay.step === "closed";
}

/** Open the shift from the shift menu, before the first sale. Same rules as `openShift` in the payment flow. */
export async function startShift(
  ctx: EngineCtx,
  openingCash: number,
): Promise<"ok" | "invalid" | "busy" | "failed"> {
  if (!Number.isSafeInteger(openingCash) || openingCash < 0 || openingCash > MAX_CASH) return "invalid";
  if (!drawerFree(ctx)) return "busy";
  const [identity, session] = await Promise.all([ctx.repo.identity(), ctx.repo.session()]);
  if (!identity || !session) return "failed";
  try {
    const shift = await ctx.repo.openShift(identity, session, openingCash, ctx.deps);
    ctx.set({ shift });
    return "ok";
  } catch {
    return "failed";
  }
}

/**
 * Cash in or out (CORE-26). Cash out needs `cash.pay_out`; without it a supervisor enters their PIN on this
 * device (CORE-07) and the grant becomes the `approvals` entry of the `cash.movement`, target = movement id.
 */
export async function recordCash(
  ctx: EngineCtx,
  input: MovementInput,
  grant?: ApprovalGrant,
): Promise<"ok" | "no_shift" | "needs_approval" | "expired" | "invalid" | "busy" | "failed"> {
  if (checkMovement(input)) return "invalid";
  if (!drawerFree(ctx)) return "busy";
  const shift = ctx.get().shift;
  if (!shift) return "no_shift";
  const needsApproval = input.kind === "pay_out" && !ctx.get().permissions.includes(PERM.payOut);
  if (needsApproval && !grant) return "needs_approval";
  if (needsApproval && grant && (grant.permission !== PERM.payOut || !isFresh(grant, ctx.deps.now())))
    return "expired";
  const [identity, session] = await Promise.all([ctx.repo.identity(), ctx.repo.session()]);
  if (!identity || !session) return "failed";
  if (needsApproval && grant?.approver_id === session.membership_id) return "needs_approval";
  try {
    const done = await ctx.repo.recordMovement(
      identity,
      session,
      shift.id,
      input,
      ctx.deps,
      needsApproval ? grant : undefined,
    );
    if ("error" in done) {
      ctx.set({ shift: await ctx.repo.currentShift(identity) });
      return "no_shift";
    }
    ctx.drawerChanged();
    return "ok";
  } catch {
    return "failed";
  }
}

/**
 * Blind close (CORE-27): only the counted cash is written; the screen never learns the expected cash. The open
 * cart stays as it is; the next payment asks for a new shift.
 */
export async function closeShift(
  ctx: EngineCtx,
  counted: number,
  note = "",
): Promise<"ok" | "no_shift" | "invalid" | "busy" | "failed"> {
  if (checkClose(counted, note)) return "invalid";
  if (!drawerFree(ctx)) return "busy";
  const shift = ctx.get().shift;
  if (!shift) return "no_shift";
  const [identity, session] = await Promise.all([ctx.repo.identity(), ctx.repo.session()]);
  if (!identity || !session) return "failed";
  try {
    await ctx.flush();
    const done = await ctx.repo.closeShift(identity, session, shift.id, counted, note, ctx.deps);
    ctx.set({ shift: await ctx.repo.currentShift(identity) });
    if ("error" in done) return "no_shift";
    ctx.drawerChanged();
    return "ok";
  } catch {
    return "failed";
  }
}

/** Cash in and out of the open shift, newest first; empty without a shift. */
export async function shiftMovements(ctx: EngineCtx): Promise<Row[]> {
  const shift = ctx.get().shift;
  if (!shift) return [];
  try {
    return await ctx.repo.movements(shift.id);
  } catch {
    return [];
  }
}

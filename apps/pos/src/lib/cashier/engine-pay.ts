// Taking the payments of an order (CORE-16, CORE-18, CORE-19): one or several tenders, settled with
// `settlePayments` (twin of money.Settle), written together once they cover the total. Functions over the engine
// context; CashierEngine exposes them as methods.

import { newReceiptToken, settlePayments } from "@pos/contracts";
import { amountDue } from "./cart";
import { CASH, MAX_TENDERS } from "./checkout";
import { billPaid } from "./engine-bills";
import type { EngineCtx, PayTender } from "./engine-state";
import { payable } from "./methods";
import { saleMutations } from "./sale-hooks";
import type { Cart, PaymentMethod } from "./types";

/**
 * One payment on the tender screen (CORE-18, CORE-19). With `partial`, an amount below what is still due is
 * kept as part of a mixed payment; without it, it is refused as `short` (CORE-16 criterion 1). Once the
 * payments cover the total, the order is written at once with all of them. A non-cash amount above what is due
 * is refused (`over`): only cash gives change.
 */
export async function payWith(
  ctx: EngineCtx,
  method: PaymentMethod,
  amount: number,
  options: { partial?: boolean; reference?: string } = {},
): Promise<void> {
  if (!ctx.get().cart || ctx.get().pay.step !== "cash" || ctx.get().pay.busy) return;
  if (!payable(method)) {
    ctx.set({ pay: { ...ctx.get().pay, error: "invalid" } });
    return;
  }
  await takeTender(
    ctx,
    {
      id: ctx.deps.id(),
      method_code: method.code,
      method_name: method.name,
      kind: method.kind === "cash" || method.code === CASH ? "cash" : "manual",
      tendered: amount,
      reference: options.reference?.trim() || null,
    },
    options.partial === true,
  );
}

/**
 * Adds one tender (any kind, kasbon included, see engine-customers.ts) and writes the order once the tenders
 * cover what is due.
 */
export async function takeTender(ctx: EngineCtx, tender: PayTender, partial: boolean): Promise<void> {
  const cart = ctx.get().cart;
  if (!cart || ctx.get().pay.step !== "cash" || ctx.get().pay.busy) return;
  if (!Number.isSafeInteger(tender.tendered) || tender.tendered <= 0) {
    ctx.set({ pay: { ...ctx.get().pay, error: "invalid" } });
    return;
  }
  if (ctx.get().pay.tenders.length >= MAX_TENDERS) {
    ctx.set({ pay: { ...ctx.get().pay, error: "too_many" } });
    return;
  }
  const tenders = [...ctx.get().pay.tenders, tender];
  // An open bill may have taken part payments already (CORE-15): only the rest is due here.
  const settled = settlePayments(
    amountDue(cart),
    tenders.map((t) => ({ kind: t.kind === "cash" ? "cash" : "other", tendered: t.tendered })),
  );
  if (settled.excess > 0) {
    ctx.set({ pay: { ...ctx.get().pay, error: "over" } });
    return;
  }
  if (settled.remaining > 0) {
    ctx.set({
      pay: partial ? { ...ctx.get().pay, tenders, error: null } : { ...ctx.get().pay, error: "short" },
    });
    return;
  }
  await finish(ctx, cart, tenders);
}

/** Take back a partial payment entered by mistake (nothing is written until the order is covered). */
export function removeTender(ctx: EngineCtx, id: string): void {
  if (ctx.get().pay.step !== "cash" || ctx.get().pay.busy) return;
  // A paid QRIS bill is money in the account: it cannot be taken back here (a refund does that).
  if (ctx.get().pay.tenders.some((t) => t.id === id && t.kind === "qris")) return;
  ctx.set({
    pay: { ...ctx.get().pay, error: null, tenders: ctx.get().pay.tenders.filter((t) => t.id !== id) },
  });
}

export async function finish(ctx: EngineCtx, cart: Cart, tenders: PayTender[]): Promise<void> {
  const session = await ctx.repo.session();
  if (!session) return;
  ctx.set({ pay: { ...ctx.get().pay, busy: true, error: null } });
  try {
    await ctx.flush();
    const done = await ctx.repo.complete(cart, session, tenders, ctx.deps, {
      shiftRequired: ctx.get().settings?.shift_required ?? true,
      // CORE-22: the digital receipt token is made here, offline, when the order is paid.
      receiptToken: newReceiptToken(),
      approvals: tenders.flatMap((t) => (t.approval ? [t.approval] : [])),
      extra: saleMutations(cart),
    });
    if ("error" in done) {
      if (done.error === "already_paid") return await ctx.newOrder(); // paid in another tab
      if (done.error === "no_shift") {
        // Another tab closed the shift: ask for a new one; the payments entered are kept.
        ctx.set({ shift: null, pay: { ...ctx.get().pay, step: "shift", busy: false, error: null } });
        return;
      }
      ctx.set({
        pay: {
          ...ctx.get().pay,
          busy: false,
          error: done.error === "not_enough" ? "short" : done.error === "over" ? "over" : "failed",
        },
      });
      return;
    }
    const { shift, ...sale } = done;
    ctx.set({ shift, pay: { step: "done", busy: false, error: null, sale, tenders: [] } });
    if (cart.open) await billPaid(ctx, cart.id);
    ctx.announcePaid({
      cart,
      sale,
      settings: ctx.get().settings,
      cashierName: session.display_name,
    });
  } catch {
    ctx.set({ pay: { ...ctx.get().pay, busy: false, error: "failed" } });
  }
}

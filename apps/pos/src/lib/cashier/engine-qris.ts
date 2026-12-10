// QRIS in the sale (CORE-17): what the engine does around `qris.ts`. The flow itself (create the bill, wait, cancel)
// lives in QrisFlow; here is the order and cashier it needs, and the paid bill becoming a payment of the sale.

import { takeTender } from "./engine-pay";
import type { EngineCtx } from "./engine-state";
import { prepaidFor } from "./prepaid-hooks";
import type { PaymentMethod } from "./types";

/** The order on screen and the signed-in person: the target of a new QRIS bill. Null when there is none. */
export async function qrisTarget(ctx: EngineCtx): Promise<{ order_id: string; actor_id: string } | null> {
  const cart = ctx.get().cart;
  const session = await ctx.repo.session();
  if (!cart || !session) return null;
  return { order_id: cart.id, actor_id: session.membership_id };
}

/**
 * A paid QRIS bill becomes one payment of the sale: `{method_code, amount: captured_amount, intent_id}`, no
 * tendered and no change. It is always kept as part of the payments (the money is in): once they cover the total,
 * the order is written with all of them (mixed payments, CORE-19).
 */
export function takeQris(
  ctx: EngineCtx,
  method: PaymentMethod,
  captured: { intent_id: string; amount: number },
): Promise<void> {
  return takeTender(
    ctx,
    {
      id: ctx.deps.id(),
      method_code: method.code,
      method_name: method.name,
      kind: "qris",
      tendered: captured.amount,
      intent_id: captured.intent_id,
    },
    true,
  );
}

/**
 * An order whose QRIS was paid before it reached the till (a QR order paid on the guest's phone): when "Bayar" opens,
 * that paid intent is taken as the first tender, so the sale completes with one tap and the money is the one the
 * provider captured. Nothing happens for an order without a prepaid answer from a module (every sale without the
 * module). Taken once per intent; an amount that does not fit what is due is left for the cashier to see (`over`).
 */
export async function applyPrepaid(ctx: EngineCtx): Promise<void> {
  const cart = ctx.get().cart;
  if (!cart || ctx.get().pay.step !== "cash" || ctx.get().pay.busy) return;
  const prepaid = await prepaidFor(cart.id);
  if (!prepaid) return;
  if (ctx.get().pay.tenders.some((t) => t.intent_id === prepaid.intent_id)) return;
  const method = ctx.get().paymentMethods.find((m) => m.code === prepaid.method_code && m.kind === "qris");
  if (!method) return;
  await takeQris(ctx, method, { intent_id: prepaid.intent_id, amount: prepaid.amount });
}

// Open bills (CORE-14), void (CORE-23), part payments and split (CORE-15) on the sale screen. Functions over the
// engine context; CashierEngine exposes them as methods. An open bill on screen is a cart with `open` set: the
// same product grid adds to it, "Simpan" sends what changed as per-line operations, "Bayar" is `order.complete`
// of the same order. Nothing here talks to the network: claims go through the hooks, writes to the outbox.

import {
  type NewMutation,
  type OrderVoidPayload,
  type Row,
  VOID_LINE_PERMISSION,
  VOID_ORDER_PERMISSION,
} from "@pos/sync";
import { type ApprovalGrant, isFresh, toApproval } from "./approval";
import { activeLines, amountDue, totals } from "./cart";
import type { EngineCtx } from "./engine-state";
import { billChanges, billDirty, billToCart, cleanLabel, heldElsewhere, liveClaim, rebase } from "./openbill";
import { copyPricing } from "./pricing";
import { type Assignment, MAX_PARTS, MIN_PARTS, previewSplit, splitPayload } from "./split";
import type { Cart, CartLine, CashierSession, OrderType, PaymentMethod, Pricing, PricingFee } from "./types";

export type VoidReason = "customer_cancelled" | "wrong_input" | "out_of_stock" | "other";
export const MAX_VOID_NOTE = 200;

type Grant = "ok" | "needs_approval" | "expired";

/** The signed-in person holds `permission`, or a fresh grant of someone else does. */
function covered(ctx: EngineCtx, permission: string, session: CashierSession, grant?: ApprovalGrant): Grant {
  if (ctx.get().permissions.includes(permission)) return "ok";
  if (!grant || grant.permission !== permission || grant.approver_id === session.membership_id)
    return "needs_approval";
  return isFresh(grant, ctx.deps.now()) ? "ok" : "expired";
}

function openCart(ctx: EngineCtx): Cart | null {
  const c = ctx.get().cart;
  return c?.open && ctx.get().pay.step === "closed" ? c : null;
}

/** Read the list and the notices again; follow the bill on screen if it changed elsewhere. */
export async function refreshBills(ctx: EngineCtx): Promise<void> {
  try {
    const [bills, billNotices] = await Promise.all([ctx.bills.views(), ctx.bills.notices()]);
    ctx.set({ bills, billNotices });
    const cart = ctx.get().cart;
    if (!cart?.open || ctx.get().pay.step !== "closed") return;
    const bill = bills.find((b) => b.id === cart.id);
    const identity = await ctx.repo.identity();
    ctx.set({
      billClaim:
        bill && identity && heldElsewhere(bill, identity.device_id, ctx.deps.now())
          ? liveClaim(bill, ctx.deps.now())
          : null,
    });
    if (!bill) {
      // Paid, split or voided on another device. Unsent items stay on screen: "Simpan" sends them and the server
      // puts them on a follow-up bill with the same label (CORE-14, sales.md rule 4).
      if (!billDirty(cart)) {
        ctx.set({ notice: { kind: "bill_closed", label: cart.open.label } });
        await leave(ctx);
      }
      return;
    }
    const next = rebase(cart, bill, ctx.get().catalog);
    if (JSON.stringify(next) !== JSON.stringify(cart)) {
      ctx.set({ cart: next });
      await ctx.bills.saveEdit(next);
    }
  } catch {
    // The next sync tries again.
  }
}

/** A hold changed (stream or claim answer): keep it on the row, show it if the bill is on screen. */
export async function claimChanged(
  ctx: EngineCtx,
  orderId: string,
  claim: { device_id: string; device_code: string; expires_at: string } | null,
): Promise<void> {
  await ctx.bills.setClaim(orderId, claim).catch(() => false);
  await refreshBills(ctx);
}

/** Back to the draft that was on screen before the bill was opened (or a new one). */
async function leave(ctx: EngineCtx): Promise<void> {
  const cart = ctx.get().cart;
  await ctx.bills.saveEdit(null);
  if (cart?.open) ctx.hooks.onBillClosed?.(cart.id);
  ctx.set({ billClaim: null });
  const identity = await ctx.repo.identity();
  const draft = identity ? await ctx.repo.loadActive(identity) : null;
  if (draft) ctx.set({ cart: draft });
  else await ctx.newOrder();
}

/** The bill on screen is paid: forget the edit and release the hold (the receipt screen still shows it). */
export async function billPaid(ctx: EngineCtx, orderId: string): Promise<void> {
  await ctx.bills.saveEdit(null);
  ctx.hooks.onBillClosed?.(orderId);
  ctx.set({ billClaim: null });
  await refreshBills(ctx);
}

/** After the "paid" screen of an open bill: back to the earlier draft. */
export const resumeAfterBill = leave;

/**
 * "Simpan" (CORE-14 rule 1). A new cart becomes an open bill with `label`; an open bill sends its changes.
 * A cart with a discount is not saved: discounts are given when the bill is paid.
 */
export async function saveBill(
  ctx: EngineCtx,
  label: string,
): Promise<"ok" | "invalid_label" | "empty" | "has_discount" | "busy" | "failed"> {
  const cart = ctx.get().cart;
  if (!cart || ctx.get().pay.step !== "closed") return "busy";
  if (cart.open) return "busy"; // an open bill is saved with `sendBill`
  const clean = cleanLabel(label);
  if (!clean) return "invalid_label";
  if (activeLines(cart).length === 0) return "empty";
  if (cart.discount || activeLines(cart).some((l) => l.discount)) return "has_discount";
  const session = await ctx.repo.session();
  if (!session) return "failed";
  try {
    await ctx.flush();
    await ctx.bills.saveNew(cart, clean, session);
    ctx.drawerChanged();
    await ctx.newOrder();
    ctx.set({ notice: { kind: "bill_saved", label: clean } });
    await refreshBills(ctx);
    return "ok";
  } catch {
    return "failed";
  }
}

/** Put an open bill on screen. The draft there stays saved and comes back when the bill is closed. */
export async function openBill(ctx: EngineCtx, id: string): Promise<"ok" | "gone" | "unsaved" | "busy"> {
  const cart = ctx.get().cart;
  if (!cart || ctx.get().pay.step !== "closed") return "busy";
  if (cart.open && cart.id === id) return "ok";
  if (cart.open && billDirty(cart)) return "unsaved";
  const identity = await ctx.repo.identity();
  const bill = await ctx.bills.view(id);
  if (!bill || !identity) return "gone";
  await ctx.flush();
  if (cart.open) ctx.hooks.onBillClosed?.(cart.id);
  const next = billToCart(bill, identity, ctx.get().catalog);
  await ctx.bills.saveEdit(next);
  ctx.set({
    cart: next,
    notice: null,
    billClaim: heldElsewhere(bill, identity.device_id, ctx.deps.now())
      ? liveClaim(bill, ctx.deps.now())
      : null,
  });
  ctx.hooks.onBillOpened?.(id);
  return "ok";
}

/** Close the bill without saving; with unsent changes only when `discard` says so. */
export async function closeBill(ctx: EngineCtx, discard = false): Promise<"ok" | "unsaved" | "busy"> {
  const cart = openCart(ctx);
  if (!cart) return "busy";
  if (billDirty(cart) && !discard) return "unsaved";
  await leave(ctx);
  return "ok";
}

/** Change the label of the bill on screen; sent with the next "Simpan". */
export function renameBill(ctx: EngineCtx, label: string): boolean {
  const clean = cleanLabel(label);
  if (!clean || !openCart(ctx)) return false;
  ctx.edit((c) => (c.open ? { ...c, open: { ...c.open, label: clean } } : c));
  return true;
}

export type SendResult = "ok" | "nothing" | "needs_reason" | "needs_approval" | "expired" | "busy" | "failed";

/**
 * "Simpan" on an open bill: what changed as `order.lines_changed`. A lower quantity on a saved line is a partial
 * void (sales.md rule 2): it needs a reason and `order.line.void`, or a supervisor (one approval per line).
 */
export async function sendBill(ctx: EngineCtx, reason = "", grant?: ApprovalGrant): Promise<SendResult> {
  const cart = openCart(ctx);
  if (!cart?.open) return "busy";
  const session = await ctx.repo.session();
  if (!session) return "failed";
  const at = ctx.deps.now().toISOString();
  const changes = billChanges(cart, at, reason.trim());
  if (changes.ops.length === 0) {
    await leave(ctx);
    return "nothing";
  }
  if (changes.decreased.length > 0) {
    if (reason.trim() === "") return "needs_reason";
    const ok = covered(ctx, VOID_LINE_PERMISSION, session, grant);
    if (ok !== "ok") return ok;
  }
  const approvals =
    changes.decreased.length > 0 && grant && !ctx.get().permissions.includes(VOID_LINE_PERMISSION)
      ? changes.decreased.map((lineId) => toApproval(grant, lineId, ctx.deps.id()))
      : [];
  try {
    await ctx.flush();
    await ctx.bills.sendChanges(cart.id, changes.ops, session, approvals);
    ctx.drawerChanged();
    const label = cart.open.label;
    await leave(ctx);
    ctx.set({ notice: { kind: "bill_saved", label } });
    await refreshBills(ctx);
    return "ok";
  } catch {
    return "failed";
  }
}

export type VoidResult =
  | "ok"
  | "needs_approval"
  | "expired"
  | "invalid"
  | "has_payments"
  | "below_paid"
  | "busy"
  | "failed";

/**
 * Void (CORE-23) on the bill on screen: some saved lines (`order.line.void`) or the whole unpaid bill
 * (`order.void`), with a reason; a supervisor's grant names the order (`target_id`). Lines not yet saved are
 * only taken off the screen (rule 1: free). A bill that took part payments cannot be voided whole, and voiding
 * lines may not take it below what was paid (sales.md rule 8).
 */
export async function voidBill(
  ctx: EngineCtx,
  input: { lineIds?: string[]; reason: VoidReason; note: string },
  grant?: ApprovalGrant,
): Promise<VoidResult> {
  const cart = openCart(ctx);
  if (!cart?.open) return "busy";
  const note = input.note.trim();
  if ((input.reason === "other" && note === "") || [...note].length > MAX_VOID_NOTE) return "invalid";
  const whole = !input.lineIds;
  const saved = (input.lineIds ?? []).filter((id) => cart.open && id in cart.open.base);
  const unsaved = (input.lineIds ?? []).filter((id) => cart.open && !(id in cart.open.base));
  if (whole && cart.open.paid_total > 0) return "has_payments";
  const without = (ids: string[]): Cart => ({
    ...cart,
    lines: cart.lines.filter((l) => !ids.includes(l.id)),
    open: cart.open
      ? {
          ...cart.open,
          base: Object.fromEntries(Object.entries(cart.open.base).filter(([k]) => !ids.includes(k))),
        }
      : undefined,
  });
  if (!whole && totals(without([...saved, ...unsaved])).total < cart.open.paid_total) return "below_paid";
  if (!whole && saved.length === 0) {
    ctx.edit(() => without(unsaved));
    return "ok";
  }
  const session = await ctx.repo.session();
  if (!session) return "failed";
  const permission = whole ? VOID_ORDER_PERMISSION : VOID_LINE_PERMISSION;
  const ok = covered(ctx, permission, session, grant);
  if (ok !== "ok") return ok;
  const payload: OrderVoidPayload = {
    order_id: cart.id,
    ...(whole ? {} : { line_ids: saved }),
    reason_code: input.reason,
    reason_note: note === "" ? null : note,
    voided_at: ctx.deps.now().toISOString(),
  };
  const approvals =
    grant && !ctx.get().permissions.includes(permission) ? [toApproval(grant, cart.id, ctx.deps.id())] : [];
  try {
    await ctx.flush();
    await ctx.bills.voidOrder(payload, session, approvals);
    ctx.drawerChanged();
    if (whole) {
      await leave(ctx);
      ctx.set({ notice: { kind: "bill_voided", label: cart.open.label } });
    } else {
      ctx.edit(() => without([...saved, ...unsaved]));
    }
    await refreshBills(ctx);
    return "ok";
  } catch {
    return "failed";
  }
}

/** Before "Bayar" on an open bill: unsent decreases go first, and a bill another device holds is not paid. */
export async function readyToPay(ctx: EngineCtx): Promise<boolean> {
  const cart = ctx.get().cart;
  if (!cart?.open) return true;
  const c = billChanges(cart, "");
  if (c.decreased.length > 0 || c.removed.length > 0) {
    ctx.set({ notice: { kind: "bill_save_first" } });
    return false;
  }
  const answer = await ctx.hooks.claimBill?.(cart.id).catch(() => null);
  if (answer && answer !== "gone" && !answer.granted) {
    ctx.set({ billClaim: answer, notice: { kind: "bill_held", device: answer.device_code } });
    return false;
  }
  const identity = await ctx.repo.identity();
  const bill = ctx.get().bills.find((b) => b.id === cart.id);
  if (!answer && bill && identity && heldElsewhere(bill, identity.device_id, ctx.deps.now())) {
    ctx.set({ notice: { kind: "bill_held", device: bill.claim?.device_code ?? "" } });
    return false;
  }
  return true;
}

export type PartResult = "ok" | "use_pay" | "no_shift" | "over" | "short" | "invalid" | "busy" | "failed";

/**
 * A part payment of the bill on screen (`order.add_payment`, CORE-15 rule 3): equal parts or a free amount, each
 * to the shift open now. The part that pays the rest is the normal "Bayar" (`order.complete`): `use_pay`.
 */
export async function payPart(
  ctx: EngineCtx,
  method: PaymentMethod,
  amount: number,
  tendered: number,
  reference = "",
  /** QRIS: the bill that was paid (`qris.ts`); `amount` is its `captured_amount`. */
  intentId?: string,
): Promise<PartResult> {
  const cart = openCart(ctx);
  if (!cart?.open) return "busy";
  if (!Number.isSafeInteger(amount) || amount <= 0 || !Number.isSafeInteger(tendered)) return "invalid";
  if (method.kind === "qris" ? !intentId : method.kind !== "cash" && method.kind !== "manual")
    return "invalid";
  if (amount >= amountDue(cart)) return "use_pay";
  if (!(await readyToPay(ctx))) return "busy";
  const identity = await ctx.repo.identity();
  const session = await ctx.repo.session();
  if (!identity || !session) return "failed";
  const shift = await ctx.repo.currentShift(identity);
  if ((ctx.get().settings?.shift_required ?? true) && !shift) return "no_shift";
  const bill = await ctx.bills.view(cart.id);
  if (!bill) return "failed";
  try {
    await ctx.flush();
    const paid = await ctx.bills.addPayment(
      bill,
      shift?.id ?? null,
      session,
      {
        method_code: method.code,
        method_name: method.name,
        kind: method.kind === "cash" ? "cash" : method.kind === "qris" ? "qris" : "manual",
        amount,
        tendered: method.kind === "cash" ? tendered : amount,
        reference,
        ...(intentId ? { intent_id: intentId } : {}),
      },
      ctx.deps,
      identity,
    );
    if ("error" in paid) return paid.error;
    ctx.drawerChanged();
    // The customer gets a slip for the money handed over (part payments have no receipt of their own otherwise).
    const settings = ctx.get().settings;
    if (settings)
      try {
        ctx.hooks.onPartPaid?.({
          cart,
          settings,
          cashierName: session.display_name,
          before: cart.open.paid_total,
          paid: {
            id: paid.id,
            method_name: method.name,
            amount: paid.amount,
            tendered: method.kind === "cash" ? Math.max(tendered, paid.amount) : paid.amount,
            paid_at: ctx.deps.now().toISOString(),
          },
        });
      } catch {
        // printing is a separate concern; the payment is saved
      }
    ctx.edit((c) =>
      c.open
        ? {
            ...c,
            open: {
              ...c.open,
              paid_total: c.open.paid_total + paid.amount,
              payments: [
                ...c.open.payments,
                {
                  id: paid.id,
                  method_code: paid.method_code,
                  amount: paid.amount,
                  shift_id: shift?.id ?? null,
                  created_at: ctx.deps.now().toISOString(),
                },
              ],
            },
          }
        : c,
    );
    ctx.set({ shift, notice: { kind: "part_paid", amount } });
    await refreshBills(ctx);
    return "ok";
  } catch {
    return "failed";
  }
}

export type SplitResult = "ok" | "unsaved" | "paid" | "invalid" | "busy" | "failed";

/** Per-item split of the bill on screen (`order.split`, CORE-15 rule 2): only a saved bill without payments. */
export async function splitBill(ctx: EngineCtx, a: Assignment, n: number): Promise<SplitResult> {
  const cart = openCart(ctx);
  if (!cart?.open) return "busy";
  if (billDirty(cart)) return "unsaved";
  if (cart.open.paid_total > 0) return "paid";
  if (!Number.isSafeInteger(n) || n < MIN_PARTS || n > MAX_PARTS) return "invalid";
  if (previewSplit(cart, a, n).problem !== "") return "invalid";
  const identity = await ctx.repo.identity();
  const session = await ctx.repo.session();
  const settings = ctx.get().settings;
  if (!identity || !session || !settings) return "failed";
  try {
    await ctx.flush();
    const now = ctx.deps.now();
    const ids = Array.from({ length: n }, () => ctx.deps.id());
    await ctx.bills.split(identity, settings, session, n, now, (numbers) =>
      splitPayload(cart, a, n, ids, numbers, ctx.deps.id, now.toISOString()),
    );
    ctx.drawerChanged();
    await leave(ctx);
    ctx.set({ notice: { kind: "bill_split", count: n } });
    await refreshBills(ctx);
    return "ok";
  } catch {
    return "failed";
  }
}

export async function dismissBillNotice(ctx: EngineCtx, id: string): Promise<void> {
  await ctx.bills.dismissNotice(id).catch(() => undefined);
  ctx.set({ billNotices: await ctx.bills.notices().catch(() => []) });
}

/** Serialises bills made from outside lines (detached cart + save), so two never take one receipt number. */
let externalTail: Promise<unknown> = Promise.resolve();
function queueExternal<T>(job: () => Promise<T>): Promise<T> {
  const run = externalTail.then(job, job);
  externalTail = run.catch(() => undefined);
  return run;
}

/** A line of a bill that does not come from the cashier's cart; the engine gives it its id, time and status. */
export type ExternalLine = Omit<CartLine, "id" | "created_at" | "status">;

export interface ExternalBill {
  /** The id of the bill when the server already fixed it (a QR order paid by QRIS: the intent names that order). */
  orderId?: string;
  label: string;
  orderType?: OrderType;
  lines: ExternalLine[];
  /**
   * The pricing block the bill must be priced with instead of the settings of the moment: the one a guest's pay-now
   * total was quoted with, so a settings change since then cannot leave the bill over or short of what was paid.
   */
  pricing?: Pricing;
  /**
   * Fees added to the pricing the bill is priced with (the settings of the moment, or `pricing`): the shipping fee of an
   * online shop order, a fixed non-taxable fee that is not a setting of the business.
   */
  extraFees?: PricingFee[];
  /** More rows and mutations of the caller, queued right after `order.save_open` in the same local transaction. */
  extra?: (
    orderId: string,
    actorId: string,
  ) => { puts?: { table: string; row: Row }[]; mutations?: NewMutation[] };
}

/**
 * An open bill made from lines that came from outside the cashier's cart (a guest's QR order the cashier accepted,
 * MOD-04). The bill is saved like "Simpan" does it (`order.save_open`, same list, same number series), without
 * touching the cart or the draft on screen. Null when nobody is signed in, there are no settings or no lines.
 */
export async function saveExternalBill(
  ctx: EngineCtx,
  input: ExternalBill,
): Promise<{ order_id: string } | null> {
  const settings = ctx.get().settings;
  const identity = await ctx.repo.identity();
  const session = await ctx.repo.session();
  const label = cleanLabel(input.label);
  if (!settings || !identity || !session || !label || input.lines.length === 0) return null;
  const now = ctx.deps.now().toISOString();
  // The receipt number is read from the stored orders (under one lock) and the new order is stored by saveNew (under
  // another, which the in-page fallback cannot nest): two of these at once would read the same "highest + 1". One at
  // a time instead; the cashier runs in one tab per device (tab-lock.ts), so a queue in this page is enough.
  const cart = await queueExternal(async () => {
    const made = await ctx.repo.detachedCart(identity, session, settings, ctx.deps);
    if (input.orderId) made.id = input.orderId;
    made.order_type = input.orderType ?? made.order_type;
    if (input.pricing) made.pricing = copyPricing(input.pricing);
    if (input.extraFees && input.extraFees.length > 0)
      made.pricing = { ...made.pricing, fees: [...(made.pricing.fees ?? []), ...input.extraFees] };
    made.lines = input.lines.map((l) => ({ ...l, id: ctx.deps.id(), created_at: now, status: "active" }));
    await ctx.bills.saveNew(made, label, session, input.extra?.(made.id, session.membership_id));
    return made;
  });
  ctx.drawerChanged();
  await refreshBills(ctx);
  return { order_id: cart.id };
}

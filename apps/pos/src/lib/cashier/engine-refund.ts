// Refund from the local history (CORE-24): the basis of a paid order, the checks, the supervisor's grant for
// `order.refund` (target = the refund id), the `refund.create` in the outbox and the "REFUND" slip. Functions over
// the engine context; CashierEngine exposes them as methods. Works offline: cash goes out of the shift open now.

import { REFUND_PERMISSION } from "@pos/sync";
import { displayReceiptNo, type ReceiptData } from "@pos/ui/print";
import { type ApprovalGrant, isFresh, toApproval } from "./approval";
import type { EngineCtx } from "./engine-state";
import { formatIssuedAt, receiptHeader } from "./print/receipt";
import {
  buildRefund,
  checkRefund,
  type RefundBasis,
  type RefundDraft,
  type RefundOut,
  type RefundProblem,
  type RefundReason,
  refundBasis,
} from "./refund";
import { SOLD } from "./repository";
import type { CashierSettings, SalePayment } from "./types";

/** The refund basis of a paid order of this device, with what this device refunded before. */
export async function basisFor(ctx: EngineCtx, orderId: string): Promise<RefundBasis | null> {
  const order = await ctx.repo.store.get("orders", orderId);
  if (!order || !SOLD.includes(String(order.status))) return null;
  const [lines, paymentRows, prior] = await Promise.all([
    ctx.repo.orderLines(order),
    ctx.repo.orderPayments(order),
    ctx.bills.refundsOf(orderId),
  ]);
  const payments: SalePayment[] = Array.isArray(order.payments)
    ? (order.payments as SalePayment[])
    : paymentRows.map((p) => ({
        id: p.id,
        method_code: String(p.method_code),
        method_name: String(p.method_code),
        kind: p.method_code === "cash" ? "cash" : "manual",
        amount: typeof p.amount === "number" ? p.amount : 0,
      }));
  return refundBasis(order, lines, payments, prior);
}

export interface RefundInput {
  orderId: string;
  qty: Record<string, number>;
  reason: RefundReason;
  note: string;
  restock: boolean;
  out: RefundOut[];
}

export type RefundAnswer =
  | { ok: true; id: string; total: number; receipt: ReceiptData | null }
  | { ok: false; reason: RefundProblem | "needs_approval" | "expired" | "unknown_order" | "failed" };

/**
 * One refund. Without `order.refund` the answer is `needs_approval` until called again with a supervisor's
 * grant (60 s). `id` is fixed by the caller across the two calls so the approval names this refund.
 */
export async function createRefund(
  ctx: EngineCtx,
  id: string,
  input: RefundInput,
  grant?: ApprovalGrant,
): Promise<RefundAnswer> {
  const session = await ctx.repo.session();
  const identity = await ctx.repo.identity();
  if (!session || !identity) return { ok: false, reason: "failed" };
  const basis = await basisFor(ctx, input.orderId);
  if (!basis) return { ok: false, reason: "unknown_order" };
  const shift = await ctx.repo.currentShift(identity);
  const draft: RefundDraft = {
    id,
    basis,
    qty: input.qty,
    reason: input.reason,
    note: input.note,
    restock: input.restock,
    out: input.out,
    shift_id: shift?.id ?? null,
    created_at: ctx.deps.now().toISOString(),
  };
  const problem = checkRefund(draft);
  if (problem) return { ok: false, reason: problem };
  const own = ctx.get().permissions.includes(REFUND_PERMISSION);
  if (!own) {
    if (!grant || grant.permission !== REFUND_PERMISSION || grant.approver_id === session.membership_id)
      return { ok: false, reason: "needs_approval" };
    if (!isFresh(grant, ctx.deps.now())) return { ok: false, reason: "expired" };
  }
  try {
    const { payload, row, result } = buildRefund(draft, ctx.deps.id);
    const approvals = !own && grant ? [toApproval(grant, id, ctx.deps.id())] : [];
    const stored = await ctx.repo.store.get("orders", input.orderId);
    // The order's status follows the refund on this device too (sales.md refund rule 6).
    const orderRow = stored
      ? {
          ...stored,
          status: refundedStatus(basis, input.qty),
          refunded_total: basis.refunded_total + result.total,
        }
      : undefined;
    await ctx.bills.createRefund(
      payload,
      { ...row, approved_by: approvals[0]?.approver_id ?? null },
      session,
      approvals,
      orderRow,
    );
    ctx.set({ shift, notice: { kind: "refunded", amount: result.total } });
    ctx.drawerChanged();
    const order = await ctx.repo.store.get("orders", input.orderId);
    const settings = ctx.get().settings;
    return {
      ok: true,
      id,
      total: result.total,
      receipt: settings
        ? refundReceipt(
            row,
            String(order?.number ?? ""),
            settings,
            identity.outlet_code,
            session.display_name,
          )
        : null,
    };
  } catch {
    return { ok: false, reason: "failed" };
  }
}

/** `refunded` once every line is refunded in full (with this refund), else `partially_refunded`. */
export function refundedStatus(
  basis: RefundBasis,
  qty: Readonly<Record<string, number>>,
): "refunded" | "partially_refunded" {
  const all = basis.lines.every((l) => l.refunded_milli + (qty[l.id] ?? 0) >= l.qty_milli);
  return all ? "refunded" : "partially_refunded";
}

/** The slip of a refund: the lines and money given back, marked "REFUND" with the original receipt number. */
export function refundReceipt(
  row: Record<string, unknown>,
  number: string,
  settings: CashierSettings,
  outletCode: string,
  cashier: string,
): ReceiptData {
  const lines = (Array.isArray(row.lines) ? row.lines : []) as Array<{
    name: string;
    qty_milli: number;
    unit_price: number;
    amount: number;
  }>;
  const out = (Array.isArray(row.payments) ? row.payments : []) as RefundOut[];
  const total = typeof row.total === "number" ? row.total : 0;
  return {
    ...receiptHeader(settings, outletCode, cashier),
    receiptNo: displayReceiptNo(number, settings.receipt?.number_prefix),
    issuedAt: formatIssuedAt(String(row.created_at), settings.timezone),
    banner: "REFUND",
    refersTo: displayReceiptNo(number, settings.receipt?.number_prefix),
    lines: lines.map((l) => ({
      name: l.name,
      qty: l.qty_milli / 1000,
      unitPrice: l.unit_price,
      total: l.amount,
    })),
    subtotal: typeof row.lines_amount === "number" ? row.lines_amount : total,
    serviceFee: (row.service_charge as number) || undefined,
    tax: (row.tax as number) || undefined,
    rounding: (row.rounding as number) || undefined,
    total,
    payments: out.map((o) => ({ method: o.method_name, amount: o.amount })),
  };
}

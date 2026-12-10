// Open bills (CORE-14) on this device, pure: the server's `open_order` entity read into a bill, the local
// outbox laid over it, a bill turned into a cart and back into per-line operations (offline-sync.md 5.1).
// No storage and no screen here; openbill-repo.ts reads and writes, engine-bills.ts drives the screen.
//
// The `open_orders` table holds the server's state (pull) and, for a bill saved here and not yet on the
// server, the local one. What the screen shows is that row with the pending outbox laid over it
// (`overlay`): a change still waiting shows at once, and a change the server rejected leaves the outbox
// and so stops showing, without any row being rewritten.

import { computeOrder, type OrderResult, serviceApplies } from "@pos/contracts";
import type { Mutation, OpenOrderLineIn, OpenOrderOp } from "@pos/sync";
import { moneyCharges, readCharges } from "./pricing";
import { readModifiers } from "./rows";
import type { Cart, CartLine, Catalog, DeviceIdentity, LineModifier, OrderType, Pricing } from "./types";

export const OPEN_ORDERS_TABLE = "open_orders";
/** Labels: the server allows 200 characters. */
export const MAX_LABEL = 200;

export interface BillLine {
  id: string;
  variant_id: string;
  product_name: string;
  variant_name: string;
  category_id: string | null;
  qty_milli: number;
  unit_price: number;
  modifiers: LineModifier[];
  tax_exempt: boolean;
  fee_flag?: boolean;
  note: string;
  created_at: string;
}

export interface BillPayment {
  id: string;
  method_code: string;
  amount: number;
  shift_id: string | null;
  created_at: string;
}

export interface BillClaim {
  device_id: string;
  device_code: string;
  expires_at: string;
}

export interface OpenBill {
  id: string;
  number: string;
  label: string;
  order_type: OrderType | null;
  device_id: string;
  parent_order_id: string | null;
  pricing: Pricing;
  rounding_adjust: number;
  paid_total: number;
  created_by: string;
  created_at: string;
  claim: BillClaim | null;
  lines: BillLine[];
  payments: BillPayment[];
}

/** What a cart that is an open bill remembers of the bill (see `billToCart`). */
export interface OpenRef {
  label: string;
  /** The label the bill had when opened; a different `label` is sent as an op. */
  base_label: string;
  /** Quantity and note of each line as the bill had it: the base the operations are computed from. */
  base: Record<string, { qty_milli: number; note: string }>;
  paid_total: number;
  rounding_adjust: number;
  payments: BillPayment[];
  parent_order_id: string | null;
}

type Data = Record<string, unknown>;
const isData = (v: unknown): v is Data => typeof v === "object" && v !== null && !Array.isArray(v);
const str = (v: unknown): string => (typeof v === "string" ? v : "");
const int = (v: unknown): number | null => (typeof v === "number" && Number.isSafeInteger(v) ? v : null);
const ORDER_TYPES: ReadonlyArray<string> = ["dine_in", "takeaway", "delivery"];
const ROUNDING = ["none", "down", "up", "nearest"] as const;

/** A decimal quantity (number or text, up to three decimals) to thousandths; null when it is not one. */
export function toMilli(v: unknown): number | null {
  const text = typeof v === "number" ? String(v) : typeof v === "string" ? v : "";
  const m = /^(\d{1,7})(?:\.(\d{1,3}))?$/.exec(text.trim());
  if (!m) return null;
  return Number(m[1]) * 1000 + Number((m[2] ?? "").padEnd(3, "0"));
}

/** Thousandths as the contract's decimal text: 3000 → "3", 1250 → "1.25". */
export function milliText(milli: number): string {
  const whole = Math.trunc(milli / 1000);
  const frac = String(milli % 1000)
    .padStart(3, "0")
    .replace(/0+$/, "");
  return frac === "" ? `${whole}` : `${whole}.${frac}`;
}

function readLine(v: unknown): BillLine | null {
  if (!isData(v)) return null;
  const qty = toMilli(v.qty);
  const price = int(v.unit_price);
  if (!str(v.id) || !str(v.variant_id) || qty === null || qty <= 0 || price === null) return null;
  return {
    id: str(v.id),
    variant_id: str(v.variant_id),
    product_name: str(v.product_name),
    variant_name: str(v.variant_name),
    category_id: str(v.category_id) || null,
    qty_milli: qty,
    unit_price: price,
    modifiers: readModifiers(v.modifiers),
    tax_exempt: v.tax_exempt === true,
    ...(v.fee_flag === true ? { fee_flag: true } : {}),
    note: str(v.note),
    created_at: str(v.created_at),
  };
}

function readPayment(v: unknown): BillPayment | null {
  if (!isData(v) || !str(v.id) || int(v.amount) === null) return null;
  return {
    id: str(v.id),
    method_code: str(v.method_code),
    amount: int(v.amount) as number,
    shift_id: str(v.shift_id) || null,
    created_at: str(v.created_at),
  };
}

/** The `open_order` entity (or a stored row) as a bill; null when it cannot be read safely. */
export function readOpenBill(v: unknown): OpenBill | null {
  if (!isData(v) || !str(v.id) || !str(v.number)) return null;
  const mode = ROUNDING.find((r) => r === v.rounding_mode) ?? "none";
  const tax = int(v.tax_rate_bp);
  const service = int(v.service_charge_bp);
  if (tax === null || service === null) return null;
  const c = isData(v.claim) ? v.claim : null;
  return {
    id: str(v.id),
    number: str(v.number),
    label: str(v.label),
    order_type: ORDER_TYPES.includes(str(v.order_type)) ? (v.order_type as OrderType) : null,
    device_id: str(v.device_id),
    parent_order_id: str(v.parent_order_id) || null,
    pricing: {
      tax_rate_bp: tax,
      tax_inclusive: v.tax_inclusive === true,
      tax_includes_service: v.tax_includes_service === true,
      service_charge_bp: service,
      service_order_types: Array.isArray(v.service_order_types)
        ? (v.service_order_types.filter((t) => ORDER_TYPES.includes(str(t))) as OrderType[])
        : [],
      rounding_mode: mode,
      rounding_unit: Math.max(int(v.rounding_unit) ?? 1, 1),
      ...readCharges(v),
    },
    rounding_adjust: int(v.rounding_adjust) ?? 0,
    paid_total: int(v.paid_total) ?? 0,
    created_by: str(v.created_by),
    created_at: str(v.created_at),
    claim:
      c && str(c.device_id) && str(c.expires_at)
        ? { device_id: str(c.device_id), device_code: str(c.device_code), expires_at: str(c.expires_at) }
        : null,
    lines: (Array.isArray(v.lines) ? v.lines : []).map(readLine).filter((l): l is BillLine => l !== null),
    payments: (Array.isArray(v.payments) ? v.payments : [])
      .map(readPayment)
      .filter((p): p is BillPayment => p !== null),
  };
}

const modsTotal = (mods: ReadonlyArray<LineModifier>): number => mods.reduce((s, m) => s + m.price_delta, 0);

/** Totals of a bill, from the same function as the server, with the split share (`rounding_adjust`). */
export function billTotals(bill: OpenBill): OrderResult {
  const p = bill.pricing;
  return computeOrder({
    lines: bill.lines.map((l) => ({
      unit_price: l.unit_price,
      modifiers_total: modsTotal(l.modifiers),
      qty_milli: l.qty_milli,
      tax_exempt: l.tax_exempt,
      fee_flag: l.fee_flag === true,
    })),
    service_charge_bp: p.service_charge_bp,
    service_applies: serviceApplies(bill.order_type, p.service_order_types),
    tax_includes_service: p.tax_includes_service,
    tax_rate_bp: p.tax_rate_bp,
    tax_inclusive: p.tax_inclusive,
    ...moneyCharges(p, bill.order_type),
    rounding_mode: p.rounding_mode,
    rounding_unit: p.rounding_unit,
    rounding_adjust: bill.rounding_adjust || undefined,
  });
}

/** Who holds the bill right now: null when no one does or the hold ran out (CORE-14 rule 5). */
export function liveClaim(bill: Pick<OpenBill, "claim">, now: Date): BillClaim | null {
  const c = bill.claim;
  if (!c) return null;
  const until = Date.parse(c.expires_at);
  return Number.isFinite(until) && until > now.getTime() ? c : null;
}

/** True when another device holds the bill: this one may add items, but not pay. */
export function heldElsewhere(bill: Pick<OpenBill, "claim">, deviceId: string, now: Date): boolean {
  const c = liveClaim(bill, now);
  return c !== null && c.device_id !== deviceId;
}

// --- the outbox laid over the server's state ---

function lineFromIn(l: OpenOrderLineIn): BillLine | null {
  return readLine(l);
}

/**
 * The bill as this device should show it: `bill` (server or local row) with the pending mutations that
 * touch it applied in outbox order. Null when a pending mutation closes it (paid, split, voided).
 */
export function overlay(bill: OpenBill, pending: ReadonlyArray<Mutation>): OpenBill | null {
  let b: OpenBill = bill;
  for (const m of pending) {
    const p = (m.payload ?? {}) as Data;
    const order = isData(p.order) ? p.order : null;
    const id = str(p.order_id) || str(order?.id);
    if (id !== b.id) continue;
    switch (m.type) {
      case "order.save_open": {
        const have = new Set(b.lines.map((l) => l.id));
        const add = (Array.isArray(p.lines) ? p.lines : [])
          .map((l) => lineFromIn(l as OpenOrderLineIn))
          .filter((l): l is BillLine => l !== null && !have.has(l.id));
        b = { ...b, label: str(order?.label) || b.label, lines: [...b.lines, ...add] };
        break;
      }
      case "order.lines_changed":
        b = applyOps(b, (Array.isArray(p.ops) ? p.ops : []) as OpenOrderOp[]);
        break;
      case "order.add_payment": {
        const pay = readPayment(p.payment);
        if (pay && !b.payments.some((x) => x.id === pay.id))
          b = { ...b, payments: [...b.payments, pay], paid_total: b.paid_total + pay.amount };
        break;
      }
      case "order.void": {
        const ids = Array.isArray(p.line_ids) ? (p.line_ids as string[]) : null;
        if (!ids) return null;
        b = { ...b, lines: b.lines.filter((l) => !ids.includes(l.id)) };
        break;
      }
      case "order.complete":
      case "order.split":
        return null;
    }
  }
  return b;
}

/** Per-line operations onto a bill, as the server would apply them when they win. */
export function applyOps(bill: OpenBill, ops: ReadonlyArray<OpenOrderOp>): OpenBill {
  let lines = bill.lines;
  let label = bill.label;
  for (const op of ops) {
    if (op.op === "add" && op.line) {
      const l = lineFromIn(op.line);
      if (l && !lines.some((x) => x.id === l.id)) lines = [...lines, l];
    } else if (op.op === "qty") {
      const q = toMilli(op.qty);
      if (q !== null && q > 0) lines = lines.map((l) => (l.id === op.line_id ? { ...l, qty_milli: q } : l));
    } else if (op.op === "note") {
      lines = lines.map((l) => (l.id === op.line_id ? { ...l, note: op.note ?? "" } : l));
    } else if (op.op === "label" && op.label) {
      label = op.label;
    }
  }
  return { ...bill, lines, label };
}

// --- bill and cart ---

/** A bill on the sale screen: same id, number and lines, so paying it is `order.complete` of the same order. */
export function billToCart(bill: OpenBill, identity: DeviceIdentity, catalog: Catalog): Cart {
  const productOf = (variantId: string) =>
    catalog.products.find((p) => p.variants.some((v) => v.id === variantId))?.id ?? "";
  return {
    id: bill.id,
    number: bill.number,
    identity,
    created_by: bill.created_by,
    created_at: bill.created_at,
    order_type: bill.order_type,
    pricing: bill.pricing,
    lines: bill.lines.map((l) => toCartLine(l, productOf(l.variant_id))),
    open: refOf(bill),
  };
}

function toCartLine(l: BillLine, productId: string): CartLine {
  return {
    id: l.id,
    product_id: productId,
    variant_id: l.variant_id,
    product_name: l.product_name,
    variant_name: l.variant_name,
    category_id: l.category_id,
    qty_milli: l.qty_milli,
    unit_price: l.unit_price,
    tax_exempt: l.tax_exempt,
    ...(l.fee_flag ? { fee_flag: true } : {}),
    note: l.note,
    status: "active",
    created_at: l.created_at,
    ...(l.modifiers.length > 0 ? { modifiers: l.modifiers } : {}),
  };
}

function refOf(bill: OpenBill): OpenRef {
  return {
    label: bill.label,
    base_label: bill.label,
    base: Object.fromEntries(bill.lines.map((l) => [l.id, { qty_milli: l.qty_milli, note: l.note }])),
    paid_total: bill.paid_total,
    rounding_adjust: bill.rounding_adjust,
    payments: bill.payments,
    parent_order_id: bill.parent_order_id,
  };
}

/**
 * The bill changed on the server (another device) while it is on this screen: take its lines and payments
 * as the new base and keep this device's own unsent edits on top. A line voided elsewhere goes away.
 */
export function rebase(cart: Cart, bill: OpenBill, catalog: Catalog): Cart {
  const old = cart.open;
  if (!old) return cart;
  const server = new Map(bill.lines.map((l) => [l.id, l]));
  const kept = cart.lines.filter((l) => !(l.id in old.base) || server.has(l.id));
  const known = new Set(kept.map((l) => l.id));
  const productOf = (variantId: string) =>
    catalog.products.find((p) => p.variants.some((v) => v.id === variantId))?.id ?? "";
  const added = bill.lines.filter((l) => !known.has(l.id)).map((l) => toCartLine(l, productOf(l.variant_id)));
  const lines = kept.map((l) => {
    const s = server.get(l.id);
    const before = old.base[l.id];
    if (!s || !before) return l;
    // A line this device did not touch follows the server.
    return {
      ...l,
      qty_milli: l.qty_milli === before.qty_milli ? s.qty_milli : l.qty_milli,
      note: l.note === before.note ? s.note : l.note,
    };
  });
  const ref = refOf(bill);
  return {
    ...cart,
    lines: [...lines, ...added],
    open: { ...ref, label: old.label === old.base_label ? bill.label : old.label },
  };
}

export interface BillChanges {
  ops: OpenOrderOp[];
  /** Saved lines whose quantity goes down: a partial void, needs a reason and `order.line.void`. */
  decreased: string[];
  /** Saved lines taken off the bill: `order.void` with `line_ids`. */
  removed: string[];
}

/** New lines of an open bill as the contract sends them (the server computes the amounts). */
export function lineIn(l: CartLine): OpenOrderLineIn {
  const mods = l.modifiers ?? [];
  return {
    id: l.id,
    variant_id: l.variant_id,
    category_id: l.category_id,
    product_name: l.product_name,
    variant_name: l.variant_name,
    qty: l.qty_milli / 1000,
    unit_price: l.unit_price,
    modifiers: mods.map((m) => ({ ...m })) as unknown as OpenOrderLineIn["modifiers"],
    modifiers_total: modsTotal(mods),
    tax_exempt: l.tax_exempt,
    ...(l.fee_flag ? { fee_flag: true } : {}),
    ...(l.note ? { note: l.note } : {}),
    created_at: l.created_at,
  };
}

/** What changed in an open-bill cart since it was opened, as operations (offline-sync.md 5.1). */
export function billChanges(cart: Cart, at: string, reason = ""): BillChanges {
  const ref = cart.open;
  const out: BillChanges = { ops: [], decreased: [], removed: [] };
  if (!ref) return out;
  for (const l of cart.lines) {
    const before = ref.base[l.id];
    if (l.status === "removed") {
      if (before) out.removed.push(l.id);
      continue;
    }
    if (!before) {
      out.ops.push({ op: "add", line: lineIn(l), at });
      continue;
    }
    if (l.qty_milli !== before.qty_milli) {
      const down = l.qty_milli < before.qty_milli;
      if (down) out.decreased.push(l.id);
      out.ops.push({
        op: "qty",
        line_id: l.id,
        qty: milliText(l.qty_milli),
        ...(down && reason ? { reason } : {}),
        at,
      });
    }
    if (l.note !== before.note) out.ops.push({ op: "note", line_id: l.id, note: l.note, at });
  }
  const label = ref.label.trim();
  if (label !== "" && label !== ref.base_label) out.ops.push({ op: "label", label, at });
  return out;
}

/** True when the open-bill cart has something not yet sent. */
export function billDirty(cart: Cart): boolean {
  const c = billChanges(cart, "");
  return c.ops.length > 0 || c.removed.length > 0;
}

/** A label typed by the cashier: trimmed, not empty, at most 200 characters. */
export function cleanLabel(text: string): string | null {
  const t = text.trim();
  return t === "" || [...t].length > MAX_LABEL ? null : t;
}

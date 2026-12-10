// Pure helpers of the purchasing screens (MOD-07). Money is whole rupiah; quantities are whole thousandths from
// `../stock/qty.js` (same rule as the server). The server computes every total; the numbers here are only a preview
// while typing, with the same rule as `purchasing/qty.go`: unit cost x quantity, rounded half up to the rupiah.
import type { Schemas } from "@pos/contracts";
import { parseQty } from "../stock/qty.js";

export type OrderStatus = Schemas["PurchasingOrderStatus"];
export type BillStatus = Schemas["PurchasingBill"]["status"];
export type ItemKind = "variant" | "ingredient";

/** The largest unit cost and quantity (in thousandths) the server accepts. */
export const MAX_UNIT_COST = 1_000_000_000;
export const MAX_QTY_MILLI = 1_000_000_000;

/** Rupiah typed by a person: digits, with dots or spaces as grouping; null when it is not a whole amount in range. */
export function parseRupiah(input: string, { min = 0, max = MAX_UNIT_COST } = {}): number | null {
  const text = input.trim().replace(/[.\s]/g, "");
  if (text === "") return null;
  if (!/^\d{1,16}$/.test(text)) return null;
  const n = Number(text);
  return Number.isSafeInteger(n) && n >= min && n <= max ? n : null;
}

/** unit cost x quantity (thousandths), rounded half up. BigInt, because the product can pass 2^53. */
export function lineTotal(unitCost: number, qtyMilli: number): number {
  return Number((BigInt(unitCost) * BigInt(qtyMilli) + 500n) / 1000n);
}

/** The preview total of a typed line; null while the quantity or the cost is not valid. */
export function previewTotal(qtyText: string, costText: string, kind: ItemKind): number | null {
  const q = parseQuantity(qtyText, kind);
  const cost = costText.trim() === "" ? 0 : parseRupiah(costText);
  if (q === null || cost === null) return null;
  return lineTotal(cost, q);
}

/** A typed quantity in thousandths: more than 0, in range, whole units for an ingredient. */
export function parseQuantity(text: string, kind: ItemKind): number | null {
  const r = parseQty(text);
  if (!r.ok || r.milli <= 0 || r.milli > MAX_QTY_MILLI) return null;
  if (kind === "ingredient" && r.milli % 1000 !== 0) return null;
  return r.milli;
}

export interface DraftLine {
  /** Present when the line is already stored; sent back so its id stays. */
  id?: string;
  kind: ItemKind;
  item_id: string;
  name: string;
  unit: string;
  qty: string;
  cost: string;
}

export type LinesResult =
  | {
      ok: true;
      lines: { id?: string; kind: ItemKind; item_id: string; qty: string; unit_cost: number }[];
      total: number;
    }
  | { ok: false; reason: "qty" | "cost"; index: number };

/** The request lines of a draft, or the first line that is not valid. Quantity text is sent as the API writes it. */
export function toRequestLines(lines: readonly DraftLine[]): LinesResult {
  const out: { id?: string; kind: ItemKind; item_id: string; qty: string; unit_cost: number }[] = [];
  let total = 0;
  for (const [index, l] of lines.entries()) {
    const q = parseQuantity(l.qty, l.kind);
    if (q === null) return { ok: false, reason: "qty", index };
    const cost = l.cost.trim() === "" ? 0 : parseRupiah(l.cost);
    if (cost === null) return { ok: false, reason: "cost", index };
    total += lineTotal(cost, q);
    out.push({
      ...(l.id ? { id: l.id } : {}),
      kind: l.kind,
      item_id: l.item_id,
      qty: milliText(q),
      unit_cost: cost,
    });
  }
  return { ok: true, lines: out, total };
}

/** Thousandths as the API's decimal text: 2500 -> "2.5". */
export function milliText(milli: number): string {
  const whole = Math.trunc(milli / 1000);
  const frac = milli % 1000;
  return frac === 0 ? String(whole) : `${whole}.${String(frac).padStart(3, "0").replace(/0+$/, "")}`;
}

export const orderTone: Record<OrderStatus, "secondary" | "warning" | "success" | "destructive" | "outline"> =
  {
    draft: "secondary",
    ordered: "warning",
    partial: "warning",
    received: "success",
    closed: "outline",
    cancelled: "destructive",
  };

export const billTone: Record<BillStatus, "warning" | "destructive" | "success"> = {
  open: "warning",
  overdue: "destructive",
  paid: "success",
};

/** What the person can do with an order in this status (the server enforces the same rules). */
export function orderActions(status: OrderStatus): {
  edit: boolean;
  place: boolean;
  receive: boolean;
  cancel: boolean;
  close: boolean;
} {
  return {
    edit: status === "draft",
    place: status === "draft",
    receive: status === "ordered" || status === "partial",
    cancel: status === "draft" || status === "ordered",
    close: status === "partial" || status === "received",
  };
}

/** Thousandths still to come on a line: ordered minus received. Never below 0. */
export function remainingMilli(orderedText: string, receivedText: string): number {
  const a = parseQty(orderedText);
  const b = parseQty(receivedText);
  const ordered = a.ok ? a.milli : 0;
  const received = b.ok ? b.milli : 0;
  return Math.max(0, ordered - received);
}

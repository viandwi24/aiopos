// One transaction in detail (CORE-34 rule 2): lines with their options, discounts, payments, refunds, and who
// acted or approved. Every amount is the server's; this only arranges and labels what it sent.
import type { Schemas } from "@pos/contracts";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import { bpToPercent } from "../settings/form.js";

export type OrderDetail = Schemas["OrderDetail"];
export type OrderLine = OrderDetail["lines"][number];
export type OrderDiscount = OrderDetail["discounts"][number];
export type LineModifier = Schemas["OrderLineModifier"];
export type VoidReasonCode = Schemas["VoidReasonCode"];
export type RefundReasonCode = Schemas["RefundReasonCode"];

const d = messages.orders.detail;

export interface ModifierText {
  name: string;
  group: string;
  price: number;
}

/**
 * The options chosen on a line (`OrderLineModifier`). The server stores the tablet's copy as it came, so rows of very
 * old apps may lack a name or carry a broken price: those are skipped or read as 0 rather than trusted.
 */
export function modifiersOf(line: Pick<OrderLine, "modifiers">): ModifierText[] {
  return (line.modifiers ?? []).flatMap((m: LineModifier | null) => {
    if (!m || typeof m.name !== "string" || m.name === "") return [];
    const price = Number.isSafeInteger(m.price_delta) ? m.price_delta : 0;
    return [{ name: m.name, group: typeof m.group_name === "string" ? m.group_name : "", price }];
  });
}

/** "Kopi susu · Large" or just "Kopi susu" when the variant is the default one. */
export function lineTitle(line: Pick<OrderLine, "product_name" | "variant_name">): string {
  const variant = line.variant_name.trim();
  if (variant === "" || variant === line.product_name || /^(default|bawaan|reguler)$/i.test(variant))
    return line.product_name;
  return `${line.product_name} · ${variant}`;
}

/** "1", "0,5" (qty is a decimal text with up to three places, shown with a comma). */
export function qtyText(qty: string): string {
  const [whole, frac = ""] = qty.split(".");
  const trimmed = frac.replace(/0+$/, "");
  return trimmed ? `${whole},${trimmed}` : (whole ?? qty);
}

/** "Diskon pesanan" or "Diskon Kopi susu", and "10%" or "Potongan". */
export function discountLabel(
  discount: OrderDiscount,
  lines: readonly OrderLine[],
): { title: string; rule: string } {
  const line = discount.order_line_id ? lines.find((l) => l.id === discount.order_line_id) : undefined;
  return {
    title: line ? fill(d.discounts.line, { item: lineTitle(line) }) : d.discounts.order,
    rule:
      discount.kind === "percent"
        ? fill(d.discounts.percent, { value: bpToPercent(discount.value) })
        : d.discounts.amount,
  };
}

/** The reason of a refund in words; a code newer than this screen shows as itself. */
export function refundReason(code: RefundReasonCode): string {
  return (d.refunds.reasons as Partial<Record<string, string>>)[code] ?? code;
}

/** The reason of a void (order or line) in words; a code newer than this screen shows as itself. */
export function voidReason(code: VoidReasonCode): string {
  return (d.void.reasons as Partial<Record<string, string>>)[code] ?? code;
}

export interface TotalRow {
  id: string;
  label: string;
  amount: number;
  /** Shown as a deduction (−). */
  minus?: boolean;
  strong?: boolean;
}

/** The totals block, leaving out zero lines that would only add noise (service, rounding, discount). */
export function totalRows(order: OrderDetail): TotalRow[] {
  const t = d.totals;
  const rows: TotalRow[] = [{ id: "subtotal", label: t.subtotal, amount: order.subtotal }];
  if (order.discount_total > 0)
    rows.push({ id: "discount", label: t.discount, amount: order.discount_total, minus: true });
  if (order.service_charge_total > 0)
    rows.push({
      id: "service",
      label: order.service_charge_bp
        ? fill(t.serviceRate, { rate: bpToPercent(order.service_charge_bp) })
        : t.service,
      amount: order.service_charge_total,
    });
  if (order.tax_total > 0) {
    const rate = order.tax_rate_bp ? bpToPercent(order.tax_rate_bp) : null;
    const label = rate === null ? t.tax : fill(order.tax_inclusive ? t.taxIncluded : t.taxRate, { rate });
    rows.push({ id: "tax", label, amount: order.tax_total });
  }
  if (order.rounding !== 0)
    rows.push({
      id: "rounding",
      label: t.rounding,
      amount: Math.abs(order.rounding),
      minus: order.rounding < 0,
    });
  rows.push({ id: "total", label: t.total, amount: order.total, strong: true });
  rows.push({ id: "paid", label: t.paid, amount: order.paid_total });
  if (order.refunded_total > 0)
    rows.push({ id: "refunded", label: t.refunded, amount: order.refunded_total, minus: true });
  return rows;
}

/** Words for the raw `channel` / `order_type` codes of an order; an unknown code is shown as it came. */
export function channelText(code: string): string {
  return d.meta.channels[code] ?? code;
}

export function orderTypeText(code: string | null | undefined): string {
  if (!code) return "";
  return d.meta.orderTypes[code] ?? code;
}

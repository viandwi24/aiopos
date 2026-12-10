// Payment methods on the pay screen (CORE-18, CORE-19): the `payment_method` sync entity as rows of the local
// `payment_methods` table, turned into what the screen offers. Pure.

import type { Row } from "@pos/sync";
import type { PaymentMethod } from "./types";

export const PAYMENT_METHODS_TABLE = "payment_methods";

/** Every business starts with cash (migration 0013); before the first sync the tablet still takes cash. */
export const CASH_METHOD: PaymentMethod = { id: "cash", code: "cash", name: "Tunai", kind: "cash", sort: 0 };

const KINDS = ["cash", "qris", "manual", "receivable"] as const;

/** Enabled methods by `sort`, then name. Rows marked archived (disabled by the owner) are left out. */
export function readPaymentMethods(rows: ReadonlyArray<Row>): PaymentMethod[] {
  const out: PaymentMethod[] = [];
  for (const r of rows) {
    if (r.archived_at) continue;
    const kind = KINDS.find((k) => k === r.kind);
    if (!kind || typeof r.code !== "string" || r.code === "" || typeof r.name !== "string" || r.name === "")
      continue;
    out.push({ id: r.id, code: r.code, name: r.name, kind, sort: typeof r.sort === "number" ? r.sort : 0 });
  }
  out.sort((a, b) => a.sort - b.sort || a.name.localeCompare(b.name, "id"));
  return out.length > 0 ? out : [CASH_METHOD];
}

/**
 * Methods the cashier can take today. QRIS and kasbon are refused by the server (`unsupported_payment`) until
 * their flows exist, so they are shown but not tappable (ux-principles section 4), with the reason.
 */
export function payable(method: PaymentMethod): boolean {
  return method.kind === "cash" || method.kind === "manual";
}

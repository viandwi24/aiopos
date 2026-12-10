// What the signed-in member may do in the chosen business, for drawing buttons and menu entries. The server sends the
// effective permissions (role + added - removed) in `GET /auth/session` (`businesses[].permissions`); an older
// server without that list falls back to the role defaults of docs/architecture/auth-and-roles.md section 4. Hiding a
// button is not a permission check: the server refuses every call the member may not make.
import type { Role } from "./api.js";

export type Permission =
  | "order.create"
  | "order.discount"
  | "order.line.void"
  | "order.void"
  | "order.refund"
  | "payment.remove_pending"
  | "receivable.create"
  | "receivable.over_limit"
  | "receivable.write_off"
  | "cash.pay_in"
  | "cash.pay_out"
  | "cash.drawer.open"
  | "shift.open_close"
  | "shift.view_expected"
  | "customer.manage"
  | "catalog.manage"
  | "stock.adjust"
  | "stock.transfer"
  | "recipes.manage"
  | "purchasing.manage"
  | "purchasing.invoice_ai"
  | "report.view"
  | "report.view_own_shift"
  | "report.view_profit"
  | "staff.manage"
  | "device.manage"
  | "settings.manage"
  | "module.manage"
  | "billing.manage"
  | "data.export"
  | "integration.manage"
  | "audit.view"
  | "tables.manage"
  | "tables.move_order"
  | "qrorder.manage"
  | "qrorder.confirm"
  | "qrorder.availability"
  | "queue.call"
  | "kitchen.manage"
  | "attendance.manage"
  | "accounting.view"
  | "accounting.manage"
  | "finance.manage"
  | "training.use"
  | "discount.manage"
  | "commission.manage"
  | "review.manage"
  | "storefront.manage"
  | "storefront.link"
  | "imei.manage"
  | "loyalty.manage"
  | "loyalty.redeem"
  | "loyalty.points_bulk"
  | "online.manage"
  | "online.accept"
  | "broadcast.manage"
  | "broadcast.consent"
  | "marketplace.manage";

const ALL: Role[] = ["owner", "manager", "supervisor", "cashier"];
const LEADS: Role[] = ["owner", "manager", "supervisor"];
const MANAGERS: Role[] = ["owner", "manager"];
const OWNER: Role[] = ["owner"];

/** Role defaults (auth-and-roles.md section 4, `matrix` in apps/api/internal/platform/auth/permission.go). */
const DEFAULTS: Record<Permission, readonly Role[]> = {
  "order.create": ALL,
  "order.discount": ALL,
  "order.line.void": LEADS,
  "order.void": LEADS,
  "order.refund": LEADS,
  "payment.remove_pending": LEADS,
  "receivable.create": ALL,
  "receivable.over_limit": LEADS,
  "receivable.write_off": OWNER,
  "cash.pay_in": ALL,
  "cash.pay_out": LEADS,
  "cash.drawer.open": LEADS,
  "shift.open_close": ALL,
  "shift.view_expected": MANAGERS,
  "customer.manage": ALL,
  "catalog.manage": MANAGERS,
  "stock.adjust": LEADS,
  "stock.transfer": MANAGERS,
  "recipes.manage": MANAGERS,
  "purchasing.manage": MANAGERS,
  "purchasing.invoice_ai": MANAGERS,
  "report.view": MANAGERS,
  "report.view_own_shift": ["supervisor"],
  "report.view_profit": MANAGERS,
  "staff.manage": MANAGERS,
  "device.manage": MANAGERS,
  "settings.manage": OWNER,
  "module.manage": OWNER,
  "billing.manage": OWNER,
  "data.export": OWNER,
  "integration.manage": OWNER,
  "audit.view": MANAGERS,
  "tables.manage": MANAGERS,
  "tables.move_order": ALL,
  "qrorder.manage": MANAGERS,
  "qrorder.confirm": ALL,
  "qrorder.availability": ALL,
  "queue.call": ALL,
  "kitchen.manage": MANAGERS,
  "attendance.manage": MANAGERS,
  "accounting.view": MANAGERS,
  "accounting.manage": OWNER,
  "finance.manage": MANAGERS,
  "training.use": ALL,
  "discount.manage": MANAGERS,
  "commission.manage": MANAGERS,
  "review.manage": MANAGERS,
  "storefront.manage": MANAGERS,
  "storefront.link": ALL,
  "imei.manage": MANAGERS,
  "loyalty.manage": MANAGERS,
  "loyalty.redeem": ALL,
  "loyalty.points_bulk": MANAGERS,
  "online.manage": MANAGERS,
  "online.accept": ALL,
  "broadcast.manage": MANAGERS,
  "broadcast.consent": ALL,
  "marketplace.manage": MANAGERS,
};

export interface MemberAccess {
  role: Role;
  permissions?: readonly string[];
}

/** True when the member holds at least one of `anyOf`. No business chosen: nothing. */
export function grants(access: MemberAccess | null | undefined, anyOf: readonly Permission[]): boolean {
  if (!access) return false;
  if (Array.isArray(access.permissions)) return anyOf.some((p) => access.permissions?.includes(p));
  return anyOf.some((p) => DEFAULTS[p].includes(access.role));
}

// Customers and kasbon on the device (CORE-30, CORE-20; docs/specs/customers.md). Pure: rows of the local
// `customers` and `receivables` tables (sync entities `customer` and `receivable`) and the pending outbox in, what
// the cashier sees out. The server re-checks every rule; the device checks first so the cashier is told at once.

import {
  type CustomerUpsertPayload,
  type Mutation,
  RECEIVABLE_PAYMENT,
  type ReceivablePaymentIn,
  type ReceivablePaymentPayload,
  type Row,
} from "@pos/sync";

export const CUSTOMERS_TABLE = "customers";
export const RECEIVABLES_TABLE = "receivables";
/** customers.md: a name is at most 100 characters. */
export const MAX_CUSTOMER_NAME = 100;
export const MAX_CUSTOMER_NOTE = 500;
/** docs/PROJECT.md "Jatuh tempo": the screen suggests seven days. */
export const DEFAULT_DUE_DAYS = 7;
/** receivable.payment: 1 to 20 payments in one mutation. */
export const MAX_REPAY_PARTS = 20;

export interface Customer {
  id: string;
  name: string;
  phone: string | null;
  note: string | null;
  /** Free-text address (PAR-19), set by the owner in the admin; used on the receipt when the business asks. */
  address?: string | null;
  /** Rupiah; null = no limit (0 = every kasbon needs a supervisor). */
  receivable_limit: number | null;
  /** SHA-256 (hex) of the token on the member card QR (PAR-23); absent when no card was made. */
  member_hash?: string;
}

/** One open kasbon as the device shows it: the synced row with the repayments still in the outbox taken off. */
export interface Kasbon {
  id: string;
  customer_id: string;
  order_id: string;
  order_number: string;
  amount: number;
  paid_amount: number;
  outstanding: number;
  due_date: string;
  created_at: string;
  /** Made on this device and not yet answered by the server. */
  pending: boolean;
}

const str = (v: unknown): string | null => (typeof v === "string" && v !== "" ? v : null);
const int = (v: unknown): number | null => (typeof v === "number" && Number.isSafeInteger(v) ? v : null);
const obj = (v: unknown): Record<string, unknown> =>
  typeof v === "object" && v !== null && !Array.isArray(v) ? (v as Record<string, unknown>) : {};

export function readCustomer(r: Row): Customer | null {
  const name = str(r.name);
  if (!name || r.archived_at) return null;
  const limit = int(r.receivable_limit);
  return {
    id: r.id,
    name,
    phone: str(r.phone),
    note: str(r.note),
    ...(str(r.address) ? { address: str(r.address) } : {}),
    ...(str(r.member_hash) ? { member_hash: str(r.member_hash) as string } : {}),
    receivable_limit: limit !== null && limit >= 0 ? limit : null,
  };
}

/** Active customers by name. */
export function readCustomers(rows: ReadonlyArray<Row>): Customer[] {
  return rows
    .flatMap((r) => readCustomer(r) ?? [])
    .sort((a, b) => a.name.localeCompare(b.name, "id", { sensitivity: "base" }));
}

/**
 * A phone number as the server keeps it: digits starting with 0 (`+62 812-3456` and `62812...` become `0812...`).
 * Empty input is null; anything that is not 8 to 15 digits afterwards is `invalid`.
 */
export function normalizePhone(input: string): string | null | "invalid" {
  let d = input.replace(/\D/g, "");
  if (d === "") return input.trim() === "" ? null : "invalid";
  if (d.startsWith("62")) d = `0${d.slice(2)}`;
  else if (d.startsWith("8")) d = `0${d}`;
  return d.length >= 8 && d.length <= 15 && d.startsWith("0") ? d : "invalid";
}

/** Part of the name (any case) or part of the number (any spelling); empty query: the first `limit` by name. */
export function searchCustomers(list: ReadonlyArray<Customer>, query: string, limit = 30): Customer[] {
  const q = query.trim().toLocaleLowerCase("id");
  if (q === "") return list.slice(0, limit);
  const digits = q.replace(/\D/g, "");
  // `0812`, `62812` and `812` all look for the part after the leading 0 of the stored number.
  const tail = digits.length >= 3 ? digits.replace(/^(62|0)/, "") : "";
  const out: Customer[] = [];
  for (const c of list) {
    const hit =
      c.name.toLocaleLowerCase("id").includes(q) ||
      (tail !== "" && c.phone !== null && c.phone.replace(/^0/, "").includes(tail));
    if (hit) out.push(c);
    if (out.length >= limit) break;
  }
  return out;
}

export interface NewCustomer {
  name: string;
  phone: string;
  note: string;
}

export type CustomerProblem =
  | "name_required"
  | "name_too_long"
  | "phone_invalid"
  | "phone_taken"
  | "note_too_long";

/** The device's checks before `customer.upsert` (customers.md CORE-30 rule 1). */
export function checkCustomer(
  input: NewCustomer,
  existing: ReadonlyArray<Customer>,
  selfId?: string,
): CustomerProblem | null {
  const name = input.name.trim().replace(/\s+/g, " ");
  if (name === "") return "name_required";
  if ([...name].length > MAX_CUSTOMER_NAME) return "name_too_long";
  if ([...input.note.trim()].length > MAX_CUSTOMER_NOTE) return "note_too_long";
  const phone = normalizePhone(input.phone);
  if (phone === "invalid") return "phone_invalid";
  if (phone && existing.some((c) => c.phone === phone && c.id !== selfId)) return "phone_taken";
  return null;
}

/** The local row and the `customer.upsert` payload of a new customer. Call `checkCustomer` first. */
export function newCustomerRows(
  id: string,
  input: NewCustomer,
): { row: Row; payload: CustomerUpsertPayload; customer: Customer } {
  const name = input.name.trim().replace(/\s+/g, " ");
  const phone = normalizePhone(input.phone);
  const note = input.note.trim() || null;
  const customer: Customer = {
    id,
    name,
    phone: phone === "invalid" ? null : phone,
    note,
    receivable_limit: null,
  };
  return {
    row: { ...customer, archived_at: null, local: true },
    payload: { id, name, ...(customer.phone ? { phone: customer.phone } : {}), ...(note ? { note } : {}) },
    customer,
  };
}

// --- kasbon ---

function readKasbon(r: Row): Kasbon | null {
  const customer = str(r.customer_id);
  const amount = int(r.amount);
  const paid = int(r.paid_amount) ?? 0;
  const due = str(r.due_date);
  if (r.archived_at || !customer || amount === null || !due) return null;
  const outstanding = int(r.outstanding) ?? amount - paid;
  return {
    id: r.id,
    customer_id: customer,
    order_id: str(r.order_id) ?? "",
    order_number: str(r.order_number) ?? "",
    amount,
    paid_amount: paid,
    outstanding: Math.max(outstanding, 0),
    due_date: due,
    created_at: str(r.created_at) ?? "",
    pending: false,
  };
}

/**
 * Open kasbon as the device knows them: synced rows, plus kasbon of sales still in the outbox, minus repayments
 * still in the outbox. A kasbon paid off here leaves the list at once (the server archives it on the next pull).
 */
export function openKasbon(rows: ReadonlyArray<Row>, pending: ReadonlyArray<Mutation>): Kasbon[] {
  const map = new Map<string, Kasbon>();
  for (const r of rows) {
    const k = readKasbon(r);
    if (k) map.set(k.id, k);
  }
  for (const m of pending) {
    if (m.type !== "order.complete") continue;
    const p = obj(m.payload);
    const order = obj(p.order);
    const customer = str(order.customer_id);
    for (const pay of Array.isArray(p.payments) ? p.payments : []) {
      const x = obj(pay);
      const id = str(x.id);
      const amount = int(x.amount);
      const due = str(x.due_date);
      if (!id || !customer || amount === null || !due || map.has(id)) continue;
      map.set(id, {
        id,
        customer_id: customer,
        order_id: str(order.id) ?? "",
        order_number: str(order.number) ?? "",
        amount,
        paid_amount: 0,
        outstanding: amount,
        due_date: due,
        created_at: str(x.created_at) ?? str(order.closed_at) ?? m.created_at,
        pending: true,
      });
    }
  }
  for (const m of pending) {
    if (m.type !== RECEIVABLE_PAYMENT) continue;
    for (const pay of Array.isArray(obj(m.payload).payments) ? (obj(m.payload).payments as unknown[]) : []) {
      const x = obj(pay);
      const k = map.get(str(x.receivable_id) ?? "");
      const amount = int(x.amount);
      if (!k || amount === null) continue;
      const paid = Math.min(k.paid_amount + amount, k.amount);
      map.set(k.id, { ...k, paid_amount: paid, outstanding: Math.max(k.outstanding - amount, 0) });
    }
  }
  return [...map.values()]
    .filter((k) => k.outstanding > 0)
    .sort((a, b) => a.due_date.localeCompare(b.due_date) || a.created_at.localeCompare(b.created_at));
}

export function kasbonOf(list: ReadonlyArray<Kasbon>, customerId: string): Kasbon[] {
  return list.filter((k) => k.customer_id === customerId);
}

export function outstandingOf(list: ReadonlyArray<Kasbon>, customerId: string): number {
  return kasbonOf(list, customerId).reduce((s, k) => s + k.outstanding, 0);
}

/** CORE-20 rule 4: open kasbon plus this one above the limit. No limit (null): never. */
export function overLimit(
  customer: Pick<Customer, "receivable_limit">,
  outstanding: number,
  amount: number,
): boolean {
  return customer.receivable_limit !== null && outstanding + amount > customer.receivable_limit;
}

/** Today in the business time zone, `YYYY-MM-DD`. */
export function localDay(now: Date, timeZone: string): string {
  return new Intl.DateTimeFormat("en-CA", {
    timeZone,
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
  }).format(now);
}

/** `YYYY-MM-DD` plus whole days (calendar arithmetic, no time zone). */
export function addDays(day: string, days: number): string {
  const [y, m, d] = day.split("-").map(Number);
  return new Date(Date.UTC(y, m - 1, d + days)).toISOString().slice(0, 10);
}

/** The due date the screen starts with: seven days from today (docs/ux/flows.md F7). */
export function defaultDueDate(now: Date, timeZone: string): string {
  return addDays(localDay(now, timeZone), DEFAULT_DUE_DAYS);
}

const DAY_RE = /^\d{4}-\d{2}-\d{2}$/;

/** The server's `due_date_required` rule: a real date, not before the day of the sale, at most two years on. */
export function checkDueDate(due: string, today: string): "ok" | "invalid" | "past" | "too_far" {
  if (!DAY_RE.test(due)) return "invalid";
  const [y, m, d] = due.split("-").map(Number);
  const date = new Date(Date.UTC(y, m - 1, d));
  if (date.toISOString().slice(0, 10) !== due) return "invalid";
  if (due < today) return "past";
  return due > maxDueDate(today) ? "too_far" : "ok";
}

/** The latest due date the server takes: two years from today (same month and day). */
export function maxDueDate(today: string): string {
  return `${Number(today.slice(0, 4)) + 2}${today.slice(4)}`;
}

/** What the kasbon panel of the pay screen shows for the order's customer (CORE-20). */
export function kasbonView(
  customers: ReadonlyArray<Customer>,
  kasbon: ReadonlyArray<Kasbon>,
  customer: { id: string; name: string; phone: string | null } | null | undefined,
  now: Date,
  timeZone: string,
): {
  customer: typeof customer;
  outstanding: number;
  limit: number | null;
  defaultDue: string;
  today: string;
  maxDue: string;
} {
  const today = localDay(now, timeZone);
  const known = customer ? customers.find((c) => c.id === customer.id) : undefined;
  return {
    customer,
    outstanding: customer ? outstandingOf(kasbon, customer.id) : 0,
    limit: known?.receivable_limit ?? null,
    defaultDue: addDays(today, DEFAULT_DUE_DAYS),
    today,
    maxDue: maxDueDate(today),
  };
}

// --- repayment (receivable.payment) ---

export interface RepayInput {
  customerId: string;
  /** What goes onto the kasbon, in rupiah. */
  amount: number;
  method_code: string;
  method_name: string;
  kind: "cash" | "manual";
  /** Cash handed over (at least `amount`); for other methods the amount. */
  tendered: number;
  reference?: string;
}

export type RepayProblem = "nothing_open" | "invalid" | "over" | "short";

export interface Repayment {
  payload: ReceivablePaymentPayload;
  /** Each kasbon repaid, oldest due first, and what is left on it. */
  parts: Array<{ kasbon: Kasbon; amount: number; left: number }>;
  change: number;
  /** All open kasbon of the customer that remain after this repayment. */
  outstandingAfter: number;
}

/**
 * Split one repayment over the customer's open kasbon, oldest due date first (customers.md "disarankan jatuh
 * tempo tertua dulu"), one payment per kasbon. Cash: the change sits on the last part (tendered - change = amount).
 */
export function planRepayment(
  open: ReadonlyArray<Kasbon>,
  input: RepayInput,
  ids: () => string,
  at: string,
  shiftId: string | null,
): Repayment | { error: RepayProblem } {
  const mine = kasbonOf(open, input.customerId);
  if (mine.length === 0) return { error: "nothing_open" };
  if (!Number.isSafeInteger(input.amount) || input.amount <= 0 || !Number.isSafeInteger(input.tendered))
    return { error: "invalid" };
  const total = mine.reduce((s, k) => s + k.outstanding, 0);
  if (input.amount > total) return { error: "over" };
  const cash = input.kind === "cash";
  if (cash && input.tendered < input.amount) return { error: "short" };
  const change = cash ? input.tendered - input.amount : 0;
  const parts: Repayment["parts"] = [];
  let rest = input.amount;
  for (const k of mine) {
    if (rest <= 0 || parts.length >= MAX_REPAY_PARTS) break;
    const amount = Math.min(rest, k.outstanding);
    parts.push({ kasbon: k, amount, left: k.outstanding - amount });
    rest -= amount;
  }
  if (rest > 0) return { error: "over" };
  const reference = (input.reference ?? "").trim();
  const payments: ReceivablePaymentIn[] = parts.map((p, i) => {
    const last = i === parts.length - 1;
    return {
      id: ids(),
      receivable_id: p.kasbon.id,
      method_code: input.method_code,
      amount: p.amount,
      ...(cash
        ? { tendered: p.amount + (last ? change : 0), change_due: last ? change : 0 }
        : reference !== ""
          ? { reference }
          : {}),
      created_at: at,
    };
  });
  return {
    payload: { customer_id: input.customerId, shift_id: cash ? shiftId : null, payments },
    parts,
    change,
    outstandingAfter: total - input.amount,
  };
}

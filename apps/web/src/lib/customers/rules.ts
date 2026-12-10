// Rules of the customers and kasbon screens (CORE-30, CORE-20): the customer form, the kasbon filters, the
// repayment and write-off checks, and who sees which button. Every rupiah figure is the server's; the only
// comparison made here is "amount typed <= outstanding the server sent", which the server checks again.
import { messages } from "#lib";
import { problemSentence } from "../api/problem.js";
import { grants, type MemberAccess } from "../auth/permissions.js";
import type { ApiProblem } from "../catalog/errors.js";
import { parseRupiah } from "../catalog/price.js";
import { fill } from "../catalog/text.js";
import { daysBefore } from "../home/summary.js";
import { dateIn } from "../time.js";
import type {
  Customer,
  CustomerCreate,
  CustomerPatch,
  CustomersQuery,
  Receivable,
  ReceivablesQuery,
} from "./api.js";

const m = messages.customers;

export const MAX_NAME = 100;
export const MAX_NOTE = 500;
export const MAX_REASON = 200;
export const MAX_REFERENCE = 100;

// Which buttons a member gets, from the effective permissions of the session (role defaults when the server sent
// none). Hiding a button is not a permission check: the server refuses the call anyway.

/** `receivable.over_limit` may set a kasbon limit. */
export function canSetLimit(member: MemberAccess | null | undefined): boolean {
  return grants(member, ["receivable.over_limit"]);
}

/** `receivable.write_off` (the owner by default). */
export function canWriteOff(member: MemberAccess | null | undefined): boolean {
  return grants(member, ["receivable.write_off"]);
}

/** `customer.manage` (every role by default). */
export function canManage(member: MemberAccess | null | undefined): boolean {
  return grants(member, ["customer.manage"]);
}

// ---- phone ----

/** The server's normalisation (customers.go NormalizePhone): digits only, 62 read as 0, 6 to 16 digits. */
export function normalizePhone(input: string): string | null {
  const text = input.trim();
  let digits = "";
  for (let i = 0; i < text.length; i += 1) {
    const c = text[i] ?? "";
    if (c >= "0" && c <= "9") digits += c;
    else if (c === " " || c === "-" || c === "." || c === "(" || c === ")") continue;
    else if (c === "+" && i === 0) continue;
    else return null;
  }
  if (digits.startsWith("62")) digits = `0${digits.slice(2)}`;
  return digits.length >= 6 && digits.length <= 16 ? digits : null;
}

/** "0812-3456-7890" for a stored "081234567890" (or an older "+62..."); groups of four from the left. */
export function phoneText(phone: string | null | undefined): string {
  if (!phone) return "";
  const digits = normalizePhone(phone) ?? phone;
  return digits.match(/.{1,4}/g)?.join("-") ?? digits;
}

// ---- customer form ----

export interface CustomerForm {
  name: string;
  phone: string;
  note: string;
  limit: string;
}

export type FormErrors = Partial<Record<keyof CustomerForm, string>>;

export function emptyForm(): CustomerForm {
  return { name: "", phone: "", note: "", limit: "" };
}

export function formOf(c: Customer): CustomerForm {
  return {
    name: c.name,
    phone: c.phone ?? "",
    note: c.note ?? "",
    limit: c.receivable_limit === null ? "" : String(c.receivable_limit),
  };
}

function cleanName(name: string): string {
  return name.trim().split(/\s+/).filter(Boolean).join(" ");
}

export function validate(form: CustomerForm): FormErrors {
  const errors: FormErrors = {};
  const name = cleanName(form.name);
  if (name === "" || [...name].length > MAX_NAME) errors.name = m.form.errors.name;
  if (form.phone.trim() !== "" && normalizePhone(form.phone) === null) errors.phone = m.form.errors.phone;
  if ([...form.note.trim()].length > MAX_NOTE) errors.note = m.form.errors.note;
  if (form.limit.trim() !== "" && parseRupiah(form.limit) === null) errors.limit = m.form.errors.limit;
  return errors;
}

export function hasErrors(errors: object): boolean {
  return Object.keys(errors).length > 0;
}

function limitOf(form: CustomerForm): number | null {
  return form.limit.trim() === "" ? null : parseRupiah(form.limit);
}

/** A new customer. The limit is only sent by a role that may set it (else the server answers 403). */
export function buildCreate(
  id: string,
  form: CustomerForm,
  mayLimit: boolean,
): CustomerCreate & { id: string } {
  const body: CustomerCreate & { id: string } = { id, name: cleanName(form.name) };
  const phone = form.phone.trim();
  if (phone !== "") body.phone = phone;
  const note = form.note.trim();
  if (note !== "") body.note = note;
  const limit = limitOf(form);
  if (mayLimit && limit !== null) body.receivable_limit = limit;
  return body;
}

/** Only the fields that changed; an emptied phone, note or limit is sent as null (the server clears it). */
export function buildPatch(c: Customer, form: CustomerForm, mayLimit: boolean): CustomerPatch {
  const body: CustomerPatch = {};
  const name = cleanName(form.name);
  if (name !== c.name) body.name = name;
  const phone = form.phone.trim();
  if (
    phone === ""
      ? c.phone !== null
      : normalizePhone(phone) !== (c.phone === null ? null : (normalizePhone(c.phone) ?? c.phone))
  )
    body.phone = phone === "" ? null : phone;
  const note = form.note.trim();
  if (note !== (c.note ?? "")) body.note = note === "" ? null : note;
  const limit = limitOf(form);
  if (mayLimit && limit !== c.receivable_limit) body.receivable_limit = limit;
  return body;
}

// ---- customer list ----

export interface CustomerFilter {
  q: string;
  withDebt: boolean;
  conflicts: boolean;
  archived: boolean;
}

export function defaultCustomerFilter(): CustomerFilter {
  return { q: "", withDebt: false, conflicts: false, archived: false };
}

export function customerFilterFromUrl(params: Pick<URLSearchParams, "get">): CustomerFilter {
  return {
    q: (params.get("q") ?? "").slice(0, 80),
    withDebt: params.get("utang") === "1",
    conflicts: params.get("konflik") === "1",
    archived: params.get("arsip") === "1",
  };
}

export function customerFilterToUrl(f: CustomerFilter): string {
  const p = new URLSearchParams();
  if (f.q.trim()) p.set("q", f.q.trim());
  if (f.withDebt) p.set("utang", "1");
  if (f.conflicts) p.set("konflik", "1");
  if (f.archived) p.set("arsip", "1");
  const text = p.toString();
  return text ? `?${text}` : "";
}

export function customersQuery(f: CustomerFilter): CustomersQuery {
  const q: CustomersQuery = {};
  const text = f.q.trim().slice(0, 80);
  if (text) q.q = text;
  if (f.withDebt) q.with_debt = true;
  if (f.conflicts) q.phone_conflicts = true;
  if (f.archived) q.include_archived = true;
  return q;
}

export function isCustomerFiltered(f: CustomerFilter): boolean {
  return customerFilterToUrl(f) !== "";
}

/** The transactions list of one customer: every day, searched by the customer's name (CORE-34 filter). */
/** Every transaction of one customer, by id (`GET /orders?customer_id=`), so a namesake never mixes in. */
export function ordersHref(customerId: string): string {
  return `/admin/transaksi?${new URLSearchParams({ customer: customerId }).toString()}`;
}

// ---- kasbon list ----

export type ReceivableTab = "open" | "overdue" | "dueSoon" | "paid" | "written_off" | "all";
export const RECEIVABLE_TABS: readonly ReceivableTab[] = [
  "open",
  "overdue",
  "dueSoon",
  "paid",
  "written_off",
  "all",
];

/** "Jatuh tempo 7 hari": open kasbon due within the next week, including the overdue ones. */
export const DUE_SOON_DAYS = 7;

export function tabFromUrl(params: Pick<URLSearchParams, "get">): ReceivableTab {
  const tab = params.get("status") ?? "";
  return (RECEIVABLE_TABS as readonly string[]).includes(tab) ? (tab as ReceivableTab) : "open";
}

export function tabToUrl(tab: ReceivableTab): string {
  return tab === "open" ? "" : `?status=${tab}`;
}

export function receivablesQuery(tab: ReceivableTab, today: string): ReceivablesQuery {
  switch (tab) {
    case "open":
      return { status: "open" };
    case "overdue":
      return { status: "open", overdue: true };
    case "dueSoon":
      return { status: "open", due_on_or_before: daysBefore(today, -DUE_SOON_DAYS) };
    case "paid":
      return { status: "paid" };
    case "written_off":
      return { status: "written_off" };
    case "all":
      return {};
  }
}

export type Tone = "success" | "info" | "warning" | "secondary" | "destructive";

export function receivableTone(r: Pick<Receivable, "status" | "days_overdue">): Tone {
  if (r.status === "paid") return "success";
  if (r.status === "written_off") return "secondary";
  return r.days_overdue > 0 ? "destructive" : "info";
}

/** Whole days from `from` to `to` (both `YYYY-MM-DD`); negative when `to` is earlier. */
export function daysBetween(from: string, to: string): number {
  const a = Date.parse(`${from}T12:00:00Z`);
  const b = Date.parse(`${to}T12:00:00Z`);
  return Math.round((b - a) / 86_400_000);
}

/** "9 Des 2026" for a `YYYY-MM-DD` day. */
export function dayText(day: string | null | undefined): string {
  return day ? dateIn(`${day}T12:00:00Z`, "UTC") : "";
}

/** How an open kasbon stands against today: late, due today, or due in n days. Null once closed. */
export function dueNote(
  r: Pick<Receivable, "status" | "days_overdue" | "due_date">,
  today: string,
): string | null {
  if (r.status !== "open") return null;
  if (r.days_overdue > 0) return fill(m.receivables.overdueDays, { n: r.days_overdue });
  const left = daysBetween(today, r.due_date);
  if (left <= 0) return m.receivables.dueToday;
  return fill(m.receivables.dueIn, { n: left });
}

// ---- repayment and write-off ----

export interface RepayForm {
  method: string;
  amount: string;
  reference: string;
}

export type RepayErrors = Partial<Record<keyof RepayForm, string>>;

interface MethodLike {
  code: string;
  kind: string;
  enabled: boolean;
}

/** Cash and the business's manual methods that are on (the server refuses others `unsupported_payment`). */
export function repayMethods<T extends MethodLike>(methods: readonly T[]): T[] {
  return methods.filter((x) => x.enabled && (x.kind === "cash" || x.kind === "manual"));
}

export function validateRepay(form: RepayForm, outstanding: number): RepayErrors {
  const errors: RepayErrors = {};
  if (form.method === "") errors.method = m.repay.errors.method;
  const amount = parseRupiah(form.amount);
  if (amount === null || amount <= 0) errors.amount = m.repay.errors.amount;
  else if (amount > outstanding) errors.amount = m.repay.errors.over;
  if ([...form.reference.trim()].length > MAX_REFERENCE) errors.reference = m.repay.errors.reference;
  return errors;
}

export function repayBody(
  id: string,
  form: RepayForm,
): { id: string; method_code: string; amount: number; reference?: string } {
  const reference = form.reference.trim();
  return {
    id,
    method_code: form.method,
    amount: parseRupiah(form.amount) ?? 0,
    ...(reference ? { reference } : {}),
  };
}

/** The reason of a write-off, or null when it is empty or too long. */
export function writeOffReason(text: string): string | null {
  const reason = text.trim();
  return reason !== "" && [...reason].length <= MAX_REASON ? reason : null;
}

// ---- phone conflict ----

/** The other customer that holds `phone` now, from a search answer; null when none matches exactly. */
export function phoneHolder<T extends Pick<Customer, "id" | "phone">>(
  phone: string,
  self: string,
  candidates: readonly T[],
): T | null {
  return candidates.find((c) => c.id !== self && c.phone === phone) ?? null;
}

export function customerProblemText(problem: ApiProblem): string {
  const e = m.errors;
  return problemSentence(
    problem,
    {
      customer_phone_taken: e.customer_phone_taken,
      customer_phone_missing: e.customer_phone_missing,
      customer_phone_conflict_changed: e.customer_phone_conflict_changed,
      receivable_limit_forbidden: e.receivable_limit_forbidden,
      customer_not_found: e.customer_not_found,
      receivable_not_found: e.receivable_not_found,
      receivable_closed: e.receivable_closed,
      repayment_exceeds_outstanding: e.repayment_exceeds_outstanding,
      unsupported_payment: e.unsupported_payment,
      payment_id_taken: e.payment_id_taken,
    },
    { forbidden: e.forbidden },
  );
}

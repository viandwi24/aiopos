// Payment methods (CORE-18): the order shown at the cashier's pay screen, the name check of a new manual
// method, and the sentence for each refusal. The server decides the code and keeps one method enabled.
import type { Schemas } from "@pos/contracts";
import { messages } from "#lib";
import { problemSentence } from "../api/problem.js";
import type { ApiProblem } from "../catalog/errors.js";
import { fill } from "../catalog/text.js";

export type PaymentMethod = Schemas["PaymentMethod"];
/** Code and name only (`GET /payment-methods/names`), readable with report.view. */
export type PaymentMethodName = Schemas["PaymentMethodName"];

export const MAX_METHODS = 20;
export const MAX_NAME = 40;

const m = messages.paymentMethods;

/** Methods in pay-screen order (`sort`, then name). */
export function ordered(methods: readonly PaymentMethod[]): PaymentMethod[] {
  return [...methods].sort((a, b) => a.sort - b.sort || a.name.localeCompare(b.name, "id"));
}

/** The codes after moving `code` by `delta`; the same order when it cannot move. */
export function moveCode(methods: readonly PaymentMethod[], code: string, delta: -1 | 1): string[] {
  const codes = ordered(methods).map((x) => x.code);
  const at = codes.indexOf(code);
  const to = at + delta;
  if (at === -1 || to < 0 || to >= codes.length) return codes;
  [codes[at], codes[to]] = [codes[to] as string, codes[at] as string];
  return codes;
}

/** Methods put in the order of `codes` (sort rewritten), for showing a move before the server answers. */
export function applyOrder(methods: readonly PaymentMethod[], codes: readonly string[]): PaymentMethod[] {
  return codes.flatMap((code, sort) => {
    const found = methods.find((x) => x.code === code);
    return found ? [{ ...found, sort }] : [];
  });
}

/** True when switching this method off would leave none enabled (the server refuses it too). */
export function isLastEnabled(methods: readonly PaymentMethod[], code: string): boolean {
  const enabled = methods.filter((x) => x.enabled);
  return enabled.length === 1 && enabled[0]?.code === code;
}

/** Why a new name cannot be sent, or null. Same name in another case counts as taken. */
export function nameProblem(name: string, methods: readonly PaymentMethod[]): string | null {
  const n = name.trim();
  if (n === "") return m.form.nameRequired;
  if ([...n].length > MAX_NAME) return fill(m.form.nameTooLong, { max: MAX_NAME });
  if (methods.some((x) => x.name.trim().toLocaleLowerCase("id") === n.toLocaleLowerCase("id")))
    return m.form.nameTaken;
  return null;
}

/** A display name for a method code seen on an order or shift, falling back to the code itself. */
export function methodName(code: string, methods: readonly Pick<PaymentMethod, "code" | "name">[]): string {
  const found = methods.find((x) => x.code === code);
  if (found) return found.name;
  if (code === "cash") return m.kinds.cash;
  if (code === "qris") return m.kinds.qris;
  if (code === "receivable") return m.kinds.receivable;
  return code;
}

export function paymentMethodProblemText(problem: ApiProblem): string {
  return problemSentence(
    problem,
    {
      payment_method_last_enabled: m.errors.payment_method_last_enabled,
      payment_method_limit: m.errors.payment_method_limit,
      payment_method_order_mismatch: m.errors.payment_method_order_mismatch,
      payment_method_not_found: m.errors.payment_method_not_found,
      payment_method_exists: m.errors.payment_method_exists,
      payment_method_code_taken: m.errors.payment_method_exists,
      mdr_invalid: m.errors.mdr_invalid,
    },
    { forbidden: m.errors.forbidden, notFound: m.errors.payment_method_not_found },
  );
}

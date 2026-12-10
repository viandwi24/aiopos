// Pure rules of the module on the cashier: how a typed or scanned number is cleaned and checked, what a line may
// still take, and the mutation that names the serials of a paid cart. Twin of the server's rules
// (apps/api/internal/modules/imei: Normalize, Check, Lines); the Luhn vectors are shared with its test.

import type { Cart } from "../../cashier/types";
import { type ImeiKind, LINES_MUTATION } from "./rows";

/** Trim, drop inner spaces, upper-case: the form the server stores. */
export function normalizeSerial(s: string): string {
  return s.replace(/\s+/g, "").toUpperCase();
}

export function luhnValid(digits: string): boolean {
  if (digits === "" || !/^[0-9]+$/.test(digits)) return false;
  let sum = 0;
  let double = false;
  for (let i = digits.length - 1; i >= 0; i--) {
    let d = digits.charCodeAt(i) - 48;
    if (double) {
      d *= 2;
      if (d > 9) d -= 9;
    }
    sum += d;
    double = !double;
  }
  return sum % 10 === 0;
}

export type SerialProblem = "invalid_format" | "bad_check_digit";

/** Null when the (normalized) serial is acceptable for the kind; else why not. */
export function checkSerial(kind: ImeiKind, serial: string): SerialProblem | null {
  if (kind === "imei") {
    if (!/^[0-9]{15}$/.test(serial)) return "invalid_format";
    return luhnValid(serial) ? null : "bad_check_digit";
  }
  return /^[A-Z0-9._/-]{3,64}$/.test(serial) ? null : "invalid_format";
}

/** How many serials a line needs: its quantity when whole, else none (a fraction of a unit has no number). */
export function serialsNeeded(qtyMilli: number): number {
  return qtyMilli > 0 && qtyMilli % 1000 === 0 ? qtyMilli / 1000 : 0;
}

export type PickResult =
  | { ok: true; serials: string[] }
  | { ok: false; why: SerialProblem | "full" | "taken" | "unknown" };

/**
 * Add a typed or scanned number to a line's picks. `available` is the sellable numbers of this variant on this
 * tablet, `taken` the numbers already picked on other lines of the cart. A number the tablet does not know is
 * refused ("unknown"): the cashier picks from what the outlet holds. A repeat on the same line changes nothing.
 */
export function pickSerial(
  kind: ImeiKind,
  raw: string,
  picks: readonly string[],
  need: number,
  available: ReadonlySet<string>,
  taken: ReadonlySet<string>,
): PickResult {
  const serial = normalizeSerial(raw);
  const bad = checkSerial(kind, serial);
  if (bad) return { ok: false, why: bad };
  if (picks.includes(serial)) return { ok: true, serials: [...picks] };
  if (picks.length >= need) return { ok: false, why: "full" };
  if (taken.has(serial)) return { ok: false, why: "taken" };
  if (!available.has(serial)) return { ok: false, why: "unknown" };
  return { ok: true, serials: [...picks, serial] };
}

/**
 * `retail.imei.lines` for a cart that has serialized lines, written right after `order.complete`. A serialized line
 * with no picks is still named (empty list) so the server can flag it `imei_missing`; a cart with none returns [].
 */
export function linesMutation(
  cart: Cart,
  serialized: ReadonlySet<string>,
  picks: ReadonlyMap<string, readonly string[]>,
): { type: typeof LINES_MUTATION; payload: Record<string, unknown> }[] {
  const lines = cart.lines
    .filter((l) => l.status === "active" && serialized.has(l.variant_id))
    .map((l) => ({ line_id: l.id, serials: [...(picks.get(l.id) ?? [])] }));
  return lines.length === 0 ? [] : [{ type: LINES_MUTATION, payload: { order_id: cart.id, lines } }];
}

/**
 * Serialized lines of the cart that still lack numbers (fewer picks than the quantity), with how many are missing in
 * total. A fractional quantity needs no numbers here (the picker already asks for a whole quantity).
 */
export function missingSerials(
  cart: Cart,
  serialized: ReadonlySet<string>,
  picks: ReadonlyMap<string, readonly string[]>,
): { lineIds: string[]; count: number } {
  const lineIds: string[] = [];
  let count = 0;
  for (const l of cart.lines) {
    if (l.status !== "active" || !serialized.has(l.variant_id)) continue;
    const lack = serialsNeeded(l.qty_milli) - (picks.get(l.id)?.length ?? 0);
    if (lack > 0) {
      lineIds.push(l.id);
      count += lack;
    }
  }
  return { lineIds, count };
}

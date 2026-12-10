// The adjustment form (CORE-29 rule 1): a direction, an amount, a reason and a note, checked the way the server
// checks them, so a mistake is said under the field instead of after a round trip. `received` only adds,
// `damaged` and `lost` only remove, `correction` goes both ways.
import { messages } from "#lib";
import type { AdjustBody, StockAdjustReason } from "./api.js";
import { fromApi, parseQty, toApi } from "./qty.js";

const e = messages.stock.adjust.errors;

export type Direction = "in" | "out";

export const ADJUST_REASONS: readonly StockAdjustReason[] = ["received", "damaged", "lost", "correction"];

export const NOTE_MAX = 200;

/** The reasons that fit a direction. */
export function reasonsFor(direction: Direction): StockAdjustReason[] {
  return ADJUST_REASONS.filter((r) => reasonFits(r, direction));
}

export function reasonFits(reason: StockAdjustReason, direction: Direction): boolean {
  if (reason === "received") return direction === "in";
  if (reason === "damaged" || reason === "lost") return direction === "out";
  return true;
}

/** The reason to preselect after the direction changes: keep it when it still fits. */
export function defaultReason(direction: Direction, current: StockAdjustReason | null): StockAdjustReason {
  if (current && reasonFits(current, direction)) return current;
  return direction === "in" ? "received" : "damaged";
}

export interface AdjustForm {
  direction: Direction;
  qty: string;
  reason: StockAdjustReason;
  note: string;
}

export type AdjustErrors = Partial<Record<"qty" | "reason" | "note", string>>;

/** The signed change in thousandths, or null while the amount is not a positive quantity. */
export function signedDelta(form: Pick<AdjustForm, "direction" | "qty">): number | null {
  const parsed = parseQty(form.qty);
  if (!parsed.ok || parsed.milli === 0) return null;
  return form.direction === "in" ? parsed.milli : -parsed.milli;
}

/** The balance after the change, for the preview line; null while either side is unknown. */
export function balanceAfter(onHand: string | null | undefined, form: Pick<AdjustForm, "direction" | "qty">) {
  const have = fromApi(onHand);
  const delta = signedDelta(form);
  return have === null || delta === null ? null : have + delta;
}

export function adjustBody(
  form: AdjustForm,
  target: { id: string; outlet_id: string; variant_id: string },
): { ok: true; body: AdjustBody } | { ok: false; errors: AdjustErrors } {
  const errors: AdjustErrors = {};
  const parsed = parseQty(form.qty);
  if (!parsed.ok)
    errors.qty =
      parsed.reason === "empty"
        ? e.qtyRequired
        : parsed.reason === "too_large"
          ? e.qtyTooLarge
          : e.qtyInvalid;
  else if (parsed.milli === 0) errors.qty = e.qtyInvalid;
  if (!reasonFits(form.reason, form.direction)) errors.reason = e.reasonDirection;
  const note = form.note.trim();
  if ([...note].length > NOTE_MAX) errors.note = e.noteTooLong;
  if (Object.keys(errors).length > 0 || !parsed.ok) return { ok: false, errors };
  const delta = form.direction === "in" ? parsed.milli : -parsed.milli;
  return {
    ok: true,
    body: {
      ...target,
      qty_delta: toApi(delta),
      reason: form.reason,
      ...(note ? { note } : {}),
    },
  };
}

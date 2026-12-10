// Cash drawer rows the cashier writes besides sales (docs/specs/cash.md): cash in and out (CORE-26) and the
// blind shift close (CORE-27). Pure: ids and time come from `deps`; no storage, no screen.
//
// Payload shapes follow apps/api/internal/core/cash (movement.go `movementIn`, shift.go `closeIn`). The server
// recomputes expected cash and variance itself; the close payload carries only what was counted.

import type { Row } from "@pos/sync";
import type { Deps } from "./cart";
import type { CashierSession, Shift } from "./types";

/** apps/api cash.go `maxMoney`: one amount or the counted cash, in rupiah. */
export const MAX_CASH = 2_000_000_000;
/** apps/api cash.go `maxNoteLen` (characters). */
export const MAX_CASH_NOTE = 500;

export type MovementKind = "pay_in" | "pay_out";
/** apps/api cash/api `Category*`. `lainnya` needs a note. */
export const MOVEMENT_CATEGORIES = ["belanja", "receh", "setoran", "lainnya"] as const;
export type MovementCategory = (typeof MOVEMENT_CATEGORIES)[number];

/** Permissions the cashier screen asks about (apps/api platform/auth/permission.go). */
export const PERM = {
  payOut: "cash.pay_out",
  shiftOpenClose: "shift.open_close",
} as const;

export interface MovementInput {
  kind: MovementKind;
  amount: number;
  category: MovementCategory;
  note: string;
}

export type MovementProblem = "amount" | "category" | "note_required" | "note_too_long";

/** What is wrong with a cash in/out before it is written, or null. Same rules as the server's `check`. */
export function checkMovement(input: MovementInput): MovementProblem | null {
  if (!Number.isSafeInteger(input.amount) || input.amount <= 0 || input.amount > MAX_CASH) return "amount";
  if (!(MOVEMENT_CATEGORIES as readonly string[]).includes(input.category)) return "category";
  const note = input.note.trim();
  if ([...note].length > MAX_CASH_NOTE) return "note_too_long";
  if (input.category === "lainnya" && note === "") return "note_required";
  return null;
}

/** The local `cash_movements` row, which is also the `cash.movement` payload. */
export function movementRow(shift: Shift, session: CashierSession, input: MovementInput, deps: Deps): Row {
  return {
    id: deps.id(),
    business_id: shift.business_id,
    outlet_id: shift.outlet_id,
    device_id: shift.device_id,
    shift_id: shift.id,
    kind: input.kind,
    amount: input.amount,
    category: input.category,
    note: input.note.trim(),
    created_by: session.membership_id,
    created_at: deps.now().toISOString(),
  };
}

/** Payload of `cash.movement`: only the fields the server reads. */
export function movementPayload(row: Row): Row {
  const { id, shift_id, kind, amount, category, note, created_at } = row;
  return { id, shift_id, kind, amount, category, note, created_at };
}

export type CloseProblem = "amount" | "note_too_long";

export function checkClose(counted: number, note: string): CloseProblem | null {
  if (!Number.isSafeInteger(counted) || counted < 0 || counted > MAX_CASH) return "amount";
  if ([...note.trim()].length > MAX_CASH_NOTE) return "note_too_long";
  return null;
}

/** The shift as closed on this device and the `shift.close` payload (counted cash only, never expected cash). */
export function closeShiftRows(
  shift: Shift,
  session: CashierSession,
  counted: number,
  note: string,
  deps: Deps,
): { row: Row; payload: Record<string, unknown> } {
  const closedAt = deps.now().toISOString();
  const closeNote = note.trim();
  return {
    row: {
      ...shift,
      status: "closed",
      closed_by: session.membership_id,
      closed_at: closedAt,
      counted_cash: counted,
      close_note: closeNote,
    },
    payload: {
      shift_id: shift.id,
      closed_at: closedAt,
      counted_cash: counted,
      ...(closeNote ? { close_note: closeNote } : {}),
    },
  };
}

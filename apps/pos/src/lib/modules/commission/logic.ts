// Pure rules of the module on the cashier: which products ask for a staff member, and the mutation that names them.
// Twin of the server's handler (apps/api/internal/modules/commission/line_staff.go).

import type { Cart } from "../../cashier/types";
import { LINES_MUTATION } from "./rows";

/** Only a service (a stylist, a mechanic) names who did it; goods are credited to whoever closes the sale. */
export function asksForStaff(productKind: string | undefined): boolean {
  return productKind === "service";
}

/**
 * `staff.commission.lines` for a cart whose active lines were given a staff member, written right after
 * `order.complete`. Lines without a choice, and removed lines, are left out; a cart with none returns [].
 */
export function linesMutation(
  cart: Cart,
  chosen: ReadonlyMap<string, { id: string; name: string }>,
): { type: typeof LINES_MUTATION; payload: Record<string, unknown> }[] {
  const lines = cart.lines
    .filter((l) => l.status === "active" && chosen.has(l.id))
    .map((l) => ({ line_id: l.id, staff_id: chosen.get(l.id)?.id }));
  return lines.length === 0 ? [] : [{ type: LINES_MUTATION, payload: { order_id: cart.id, lines } }];
}

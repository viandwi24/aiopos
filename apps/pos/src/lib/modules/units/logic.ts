// Pure rules of the module on the cashier: the price of a line from its unit and quantity, and the mutation that
// names the units of a paid cart. Twin of the server's rules (apps/api/internal/modules/units); the tier choice
// passes the shared vectors (packages/contracts/test-vectors/stock-units/convert.json).

import { tierPrice } from "@pos/contracts";
import type { Cart, CartLine } from "../../cashier/types";
import { LINES_MUTATION, type VariantUnitsRow } from "./rows";

/**
 * The unit price of a line from the unit setup: an extra unit takes the tier its quantity reaches, else its own price;
 * the base unit takes a tier only when one applies (else null: the variant's price stays, whatever a module made it).
 */
export function unitLinePrice(line: CartLine, row: VariantUnitsRow | undefined): number | null {
  if (!line.unit || !row) return null;
  if (line.unit.id === null) {
    return row.base_tiers.some((t) => t.min_qty_milli <= line.qty_milli)
      ? tierPrice(line.base_price ?? line.unit_price, row.base_tiers, line.qty_milli)
      : null;
  }
  const unit = row.units.find((u) => u.id === line.unit?.id);
  return unit ? tierPrice(unit.price, unit.tiers, line.qty_milli) : null;
}

/** `retail.units.lines` for a cart whose lines carry units, written right after `order.complete`. */
export function linesMutation(
  cart: Cart,
): { type: typeof LINES_MUTATION; payload: Record<string, unknown> }[] {
  const lines = cart.lines
    .filter((l) => l.status === "active" && l.unit)
    .map((l) => ({
      line_id: l.id,
      unit_id: l.unit?.id ?? null,
      unit_name: l.unit?.name ?? "",
      unit_factor_milli: l.unit?.factor_milli ?? 1000,
    }));
  return lines.length === 0 ? [] : [{ type: LINES_MUTATION, payload: { order_id: cart.id, lines } }];
}

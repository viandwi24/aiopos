// What the sale asks of the module synchronously: the extra mutation of a paid cart. The slot component fills
// `state.ts` from the local store; importing this file registers the hook, so it is live whenever the module's chunk
// is loaded. While the module is off its chunk never loads and the hook never exists: the cashier is the cashier
// without the module.

import { registerPayGuard } from "../../cashier/pay-guards";
import { registerSaleHook } from "../../cashier/sale-hooks";
import { fill } from "../../messages/index";
import { registry } from "../index";
import { linesMutation, missingSerials } from "./logic";
import { imeiMessages as m } from "./messages";
import { IMEI_KEY } from "./rows";
import { allPicks, flagLines, markSold, serializedVariants, setPicks } from "./state";

/** The module is on for this business (the registry knows it from the `business_module` entity). */
const on = (): boolean => registry.isActive(IMEI_KEY);

registerSaleHook((cart) => {
  if (!on()) return [];
  const out = linesMutation(cart, serializedVariants(), allPicks());
  for (const m of out) {
    const lines = (m.payload.lines ?? []) as { line_id: string; serials: string[] }[];
    markSold(lines.flatMap((l) => l.serials));
    // The picks are in the outbox now; drop them so they do not linger after the sale.
    for (const l of lines) setPicks(l.line_id, []);
  }
  return out;
});

// "Bayar" is stopped while a serialized line lacks its numbers, with the lines outlined (the sale is never refused by
// the server for this, it only flags `imei_missing`; at the till the cashier can still fix it in seconds).
registerPayGuard((cart) => {
  if (!on()) return null;
  const { lineIds, count } = missingSerials(cart, serializedVariants(), allPicks());
  flagLines(lineIds);
  return count === 0 ? null : { message: fill(m.missing, { count }), lineIds };
});

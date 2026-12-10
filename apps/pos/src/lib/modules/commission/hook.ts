// What the sale asks of the module synchronously: the extra mutation of a paid cart. The slot component fills
// `state.ts`; importing this file registers the hook, so it is live whenever the module's chunk is loaded. While the
// module is off its chunk never loads and the hook never exists: the cashier is the cashier without the module.
import { registerSaleHook } from "../../cashier/sale-hooks";
import { registry } from "../index";
import { linesMutation } from "./logic";
import { COMMISSION_KEY } from "./rows";
import { allStaff, setStaff } from "./state";

const on = (): boolean => registry.isActive(COMMISSION_KEY);

registerSaleHook((cart) => {
  if (!on()) return [];
  const out = linesMutation(cart, allStaff());
  // The choices are in the outbox now; drop them so they do not linger after the sale.
  for (const l of cart.lines) setStaff(l.id, null);
  return out;
});

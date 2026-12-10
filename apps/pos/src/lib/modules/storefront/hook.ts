// The payment screen asks "was this bill paid already?" (cashier/prepaid-hooks.ts). Importing this file registers the
// answer, so it is live whenever the module's chunk is loaded; while the module is off the chunk never loads.
import { registerPrepaidHook } from "../../cashier/prepaid-hooks";
import { prepaidOf } from "./logic";
import type { StorefrontOrderRow } from "./rows";

/** Reads the local copy of the shop orders; set by the module's state. */
export const shared: { read: (() => Promise<StorefrontOrderRow[]>) | null } = { read: null };

registerPrepaidHook(async (cartId) => {
  if (!shared.read) return null;
  return prepaidOf(await shared.read(), cartId);
});

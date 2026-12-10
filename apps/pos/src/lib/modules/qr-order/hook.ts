// The payment screen asks "was this bill paid already?" (cashier/prepaid-hooks.ts). Importing this file registers the
// answer, so it is live whenever the module's chunk is loaded; while the module is off the chunk never loads and the
// cashier is the cashier without it. The module's state fills `shared.read` when it first sees the device's store.
import { registerPrepaidHook } from "../../cashier/prepaid-hooks";
import { prepaidOf } from "./logic";
import type { QrOrderRow } from "./rows";

/** Reads the local copy of the QR orders (accepted ones stay there, archived); set by the module's state. */
export const shared: { read: (() => Promise<QrOrderRow[]>) | null } = { read: null };

registerPrepaidHook(async (cartId) => {
  if (!shared.read) return null;
  return prepaidOf(await shared.read(), cartId);
});

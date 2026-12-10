// Opening a role screen (PKG-02): the store, the identity and the token of this device, or where to go instead.
// An unpaired or revoked tablet goes to pairing; a tablet paired for another role goes to that role's screen.
// Not for the cashier, which has its own opening (`openCashier`).

import type { LocalStore } from "@pos/sync";
import { openCashierStore } from "../cashier/store";
import type { DeviceIdentity } from "../cashier/types";
import { deviceState, readIdentity, readToken } from "../device/storage";
import { type DeviceRole, parseRole, type RolePath, rolePath } from "./role";

export type Boot =
  | { ok: true; store: LocalStore; identity: DeviceIdentity; token: () => Promise<string | undefined> }
  | { ok: false; to: "/pasang" | RolePath };

export async function bootRole(role: DeviceRole): Promise<Boot> {
  try {
    const store = await openCashierStore();
    if ((await deviceState(store)) !== "paired") return { ok: false, to: "/pasang" };
    const identity = await readIdentity(store);
    if (!identity) return { ok: false, to: "/pasang" };
    const mine = parseRole(identity.role);
    if (mine !== role) return { ok: false, to: rolePath(mine) };
    return { ok: true, store, identity, token: () => readToken(store) };
  } catch {
    return { ok: false, to: "/pasang" };
  }
}

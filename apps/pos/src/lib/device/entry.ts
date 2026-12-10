// Where `/` sends the tablet (K-01, K-02): not paired → pairing; paired or revoked → the screen of its role. A cashier
// goes to the till, which shows the PIN screen when nobody is signed in or the screen is locked, the sale when
// someone is, and the revoked notice with "Pasang lagi" when the server refused the device. A customer display, a queue
// screen and a kiosk go to their own full screen (PKG-02, docs/specs/device-roles.md).

import { type DeviceRole, type RolePath, rolePath } from "../roles/role";
import type { DeviceState } from "./storage";

export type EntryPath = "/pasang" | RolePath;

export function entryPath(state: DeviceState | null, role?: DeviceRole): EntryPath {
  return state === "unpaired" ? "/pasang" : rolePath(role);
}

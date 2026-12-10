// Where pairing keeps its result on this device: the local store's meta (the same IndexedDB as the sales).
// The identity is what the cashier screen needs (receipt numbers, who sold where); the token is what
// the sync calls send. TODO: on Android the token should move to the Keystore (Capacitor plugin, #10).

import type { LocalStore } from "@pos/sync";
import { META } from "../cashier/repository";
import type { DeviceIdentity } from "../cashier/types";
import { META_EXIT_PIN } from "../roles/role";

export const META_TOKEN = META.token;
/** Set when the server stops accepting the token (device revoked). */
export const META_REVOKED = META.revoked;

export interface Pairing {
  identity: DeviceIdentity;
  token: string;
  /** A kiosk's exit PIN hash (PKG-02); never a staff row. */
  exitPinHash?: string;
}

/**
 * Token, then identity, and the revoked mark last. A tablet that is paired again after a revoke keeps saying
 * "revoked" until every write is done, so a tab closed halfway never shows old identity with a new token as paired.
 * A first pairing has no revoked mark: with only the token written it is still unpaired.
 */
export async function savePairing(store: LocalStore, pairing: Pairing): Promise<void> {
  // The kiosk's exit hash first: with the token already there but no hash, a kiosk would have no way out.
  await store.setMeta(META_EXIT_PIN, pairing.exitPinHash ?? null);
  await store.setMeta(META_TOKEN, pairing.token);
  await store.setMeta(META.device, pairing.identity);
  await store.setMeta(META_REVOKED, null);
}

export async function readIdentity(store: LocalStore): Promise<DeviceIdentity | undefined> {
  return store.getMeta<DeviceIdentity>(META.device);
}

export async function readToken(store: LocalStore): Promise<string | undefined> {
  return store.getMeta<string>(META_TOKEN);
}

export type DeviceState = "unpaired" | "paired" | "revoked";

export async function deviceState(store: LocalStore): Promise<DeviceState> {
  if (!(await readIdentity(store))) return "unpaired";
  return (await store.getMeta<string | null>(META_REVOKED)) ? "revoked" : "paired";
}

/** The server refused the token. Sales stay on the device; the screens ask for a new pairing. */
export async function markRevoked(store: LocalStore, at: Date): Promise<void> {
  await store.setMeta(META_REVOKED, at.toISOString());
}

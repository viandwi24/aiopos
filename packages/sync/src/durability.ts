// Two guards for browsers, where IndexedDB can be thrown away by the browser (docs/architecture/offline-sync.md;
// decision on issue #12). They do not replace syncing quickly; they make the loss visible and less likely.
//
// 1. Ask the browser to keep this site's data (`navigator.storage.persist()`), and report the answer.
// 2. Remember outside IndexedDB that this device was installed, so an empty database is recognised as a
//    LOSS (tell the user, bootstrap again) and not mistaken for a brand-new device.
import type { LocalStore } from "./types";

// ---- 1. persistent storage ------------------------------------------------------------------

/** The part of `navigator.storage` we use. */
export interface StorageManagerLike {
  persist?: () => Promise<boolean>;
  persisted?: () => Promise<boolean>;
}

/** `persistent`: the browser promised not to clear the data under pressure. `best_effort`: it may. `unsupported`: no API. */
export type PersistState = "persistent" | "best_effort" | "unsupported";

function defaultStorage(): StorageManagerLike | undefined {
  return (globalThis as { navigator?: { storage?: StorageManagerLike } }).navigator?.storage;
}

/** Read the current state without asking (for the device settings screen). */
export async function persistentStorageState(
  storage: StorageManagerLike | undefined = defaultStorage(),
): Promise<PersistState> {
  if (!storage?.persisted) return "unsupported";
  try {
    return (await storage.persisted()) ? "persistent" : "best_effort";
  } catch {
    return "unsupported";
  }
}

/**
 * Ask the browser to keep the data. Call it when the device is installed. A browser may refuse (some ask
 * the user, some decide by how much the site is used); a refusal is not an error, the caller shows the state.
 */
export async function requestPersistentStorage(
  storage: StorageManagerLike | undefined = defaultStorage(),
): Promise<PersistState> {
  if (!storage?.persist) return "unsupported";
  try {
    if (await storage.persist()) return "persistent";
    return (await persistentStorageState(storage)) === "persistent" ? "persistent" : "best_effort";
  } catch {
    return "unsupported";
  }
}

// ---- 2. lost-database detection -------------------------------------------------------------

/** Small key/value store that is NOT IndexedDB (localStorage in a browser). */
export interface MarkerStorage {
  getItem(key: string): string | null;
  setItem(key: string, value: string): void;
}

/** What we remember about an installed device, in the marker and again inside the database. */
export interface InstallMarker {
  device_id: string;
  installed_at: string;
  /** How many times the database was found empty after install and set up again. */
  lost_count: number;
}

export type LocalDataState =
  /** Neither the marker nor the database knows this device: first start. */
  | { state: "new" }
  /** The database has the install record. */
  | { state: "ok"; marker: InstallMarker }
  /** The marker says "installed" but the database is empty: the browser lost it. Tell the user, bootstrap again. */
  | { state: "lost"; marker: InstallMarker };

export const MARKER_KEY = "pos.install";
const META_KEY = "install";

function defaultMarkerStorage(): MarkerStorage | undefined {
  try {
    return (globalThis as { localStorage?: MarkerStorage }).localStorage;
  } catch {
    return undefined; // some browsers throw when storage is blocked
  }
}

function readMarker(markers: MarkerStorage | undefined): InstallMarker | undefined {
  try {
    const raw = markers?.getItem(MARKER_KEY);
    return raw ? (JSON.parse(raw) as InstallMarker) : undefined;
  } catch {
    return undefined;
  }
}

/** Look at the database and the marker. Call it before the first read of business data. */
export async function checkLocalData(
  store: LocalStore,
  markers: MarkerStorage | undefined = defaultMarkerStorage(),
): Promise<LocalDataState> {
  const inside = await store.getMeta<InstallMarker>(META_KEY);
  const outside = readMarker(markers);
  if (inside) {
    // the marker may have been cleared on its own (user cleared "site settings"): put it back
    if (!outside) writeMarker(markers, inside);
    return { state: "ok", marker: inside };
  }
  if (outside) return { state: "lost", marker: outside };
  return { state: "new" };
}

function writeMarker(markers: MarkerStorage | undefined, marker: InstallMarker): void {
  try {
    markers?.setItem(MARKER_KEY, JSON.stringify(marker));
  } catch {
    // storage full or blocked: detection is weaker, but the sale must not fail because of it
  }
}

/**
 * Record that this device is installed (first start, or setting up again after a loss: pass the
 * `lost` marker as `previous` so `lost_count` goes up). Writes the database first, then the marker.
 */
export async function markInstalled(
  store: LocalStore,
  options: { device_id: string; previous?: InstallMarker; now?: () => Date },
  markers: MarkerStorage | undefined = defaultMarkerStorage(),
): Promise<InstallMarker> {
  const marker: InstallMarker = {
    device_id: options.device_id,
    installed_at: (options.now?.() ?? new Date()).toISOString(),
    lost_count: options.previous ? options.previous.lost_count + 1 : 0,
  };
  await store.setMeta(META_KEY, marker);
  writeMarker(markers, marker);
  return marker;
}

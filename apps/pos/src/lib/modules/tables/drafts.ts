// The table chosen for a cart that is not saved yet. The server does not know the order until "Simpan" makes it an
// open bill, so the choice waits on the device (local meta) and goes to the outbox right after `order.save_open`.
import type { LocalStore } from "@pos/sync";

const KEY = "fnb.tables.drafts";
/** Old drafts of carts that were never saved are forgotten beyond this many. */
const KEEP = 30;

export type Drafts = Record<string, string[]>;

export async function readDrafts(store: LocalStore): Promise<Drafts> {
  const raw = await store.getMeta<unknown>(KEY);
  if (typeof raw !== "object" || raw === null || Array.isArray(raw)) return {};
  const out: Drafts = {};
  for (const [cart, ids] of Object.entries(raw)) {
    if (Array.isArray(ids)) out[cart] = ids.filter((t): t is string => typeof t === "string");
  }
  return out;
}

/** The drafts with `cartId` set to `ids` (empty: forgotten). Insertion order decides what is dropped first. */
export function withDraft(drafts: Drafts, cartId: string, ids: ReadonlyArray<string>): Drafts {
  const next: Drafts = {};
  for (const [k, v] of Object.entries(drafts)) if (k !== cartId) next[k] = v;
  if (ids.length > 0) next[cartId] = [...ids];
  const keys = Object.keys(next);
  for (const k of keys.slice(0, Math.max(0, keys.length - KEEP))) delete next[k];
  return next;
}

export async function writeDrafts(store: LocalStore, drafts: Drafts): Promise<void> {
  await store.setMeta(KEY, drafts);
}

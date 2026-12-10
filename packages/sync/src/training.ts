// Practice data (docs/specs/training-mode.md). Training runs on a second local database that is filled from the
// real one when it starts and thrown away when it ends. Nothing here ever touches the real outbox: rows and meta are
// read from the source, and everything is written to the target only. The pull cursor, the device token and the
// outbox are never copied, so a practice store cannot be pushed even by mistake.

import type { LocalStore, Row } from "./types";

export interface TrainingCopy {
  /** Tables whose rows are copied as they are (catalog, staff, settings tables). Never an order or money table. */
  tables: ReadonlyArray<string>;
  /**
   * Meta keys to copy. The function may change the value on its way in (a practice outlet code, a receipt header);
   * returning `undefined` skips the key. A key that is not listed is never copied.
   */
  meta: Readonly<Record<string, (value: unknown) => unknown>>;
}

const CHUNK = 400;

/** Copy configuration (not transactions) from `source` into `target`. `source` is only read. */
export async function copyForTraining(
  source: LocalStore,
  target: LocalStore,
  copy: TrainingCopy,
): Promise<{ rows: number }> {
  let rows = 0;
  for (const table of copy.tables) {
    const all: Row[] = await source.list(table);
    for (let i = 0; i < all.length; i += CHUNK) {
      await target.write({ puts: all.slice(i, i + CHUNK).map((row) => ({ table, row })) });
    }
    rows += all.length;
  }
  for (const [key, change] of Object.entries(copy.meta)) {
    const value = await source.getMeta(key);
    if (value === undefined) continue;
    const next = change(value);
    if (next !== undefined) await target.setMeta(key, next);
  }
  return { rows };
}

/**
 * Drop a whole practice database. Only for a store that holds practice data: the real store never deletes
 * (docs/architecture/offline-sync.md). Resolves when the browser has removed it (or there was none).
 */
export function deleteIndexedDbStore(
  name: string,
  factory: IDBFactory = indexedDB,
  timeoutMs = 5000,
): Promise<void> {
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error("practice database did not close")), timeoutMs);
    const request = factory.deleteDatabase(name);
    request.onsuccess = () => {
      clearTimeout(timer);
      resolve();
    };
    request.onerror = () => {
      clearTimeout(timer);
      reject(request.error);
    };
    // `blocked` is not an error: the delete goes on as soon as the other connection closes (or the timeout ends it).
  });
}

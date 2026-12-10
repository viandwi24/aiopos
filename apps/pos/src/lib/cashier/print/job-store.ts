// Print jobs on the device (CORE-21 rule 5: a failed print is queued and can be repeated, even after the app
// restarts). The queue itself lives in @pos/ui/print; this is its `JobStore`.
//
// A database of its own, not the sync store: jobs are not data to sync, and finished ones should leave
// (the sync store never deletes). Receipts that printed are pruned after a few days.

import type { JobStore, PrintJob } from "@pos/ui/print";

export const PRINT_DB_NAME = "pos-print";
const DB_VERSION = 1;
const JOBS = "jobs";

function wrap<T>(request: IDBRequest<T>): Promise<T> {
  return new Promise((resolve, reject) => {
    request.onsuccess = () => resolve(request.result);
    request.onerror = () => reject(request.error);
  });
}

function done(tx: IDBTransaction): Promise<void> {
  return new Promise((resolve, reject) => {
    tx.oncomplete = () => resolve();
    tx.onerror = () => reject(tx.error);
    tx.onabort = () => reject(tx.error ?? new Error("print job transaction aborted"));
  });
}

export class IdbJobStore implements JobStore {
  private constructor(private readonly db: IDBDatabase) {}

  /**
   * Opens the print database. A request that another page keeps pending (an old tab, a half-done delete) never
   * answers; after `timeoutMs` this rejects so the cashier shows "failed to open" instead of loading forever.
   */
  static open(factory: IDBFactory = indexedDB, timeoutMs = 8000): Promise<IdbJobStore> {
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => reject(new Error("print database did not open")), timeoutMs);
      const open = factory.open(PRINT_DB_NAME, DB_VERSION);
      open.onupgradeneeded = () => {
        const jobs = open.result.createObjectStore(JOBS, { keyPath: "id" });
        jobs.createIndex("key", "key", { unique: true });
      };
      open.onsuccess = () => {
        clearTimeout(timer);
        resolve(new IdbJobStore(open.result));
      };
      open.onerror = () => {
        clearTimeout(timer);
        reject(open.error);
      };
      open.onblocked = () => {
        clearTimeout(timer);
        reject(new Error("print database is blocked by another tab"));
      };
    });
  }

  private store(mode: IDBTransactionMode): { tx: IDBTransaction; jobs: IDBObjectStore } {
    const tx = this.db.transaction(JOBS, mode);
    return { tx, jobs: tx.objectStore(JOBS) };
  }

  get(id: string): Promise<PrintJob | undefined> {
    return wrap<PrintJob | undefined>(this.store("readonly").jobs.get(id));
  }

  getByKey(key: string): Promise<PrintJob | undefined> {
    return wrap<PrintJob | undefined>(this.store("readonly").jobs.index("key").get(key));
  }

  async put(job: PrintJob): Promise<void> {
    const { tx, jobs } = this.store("readwrite");
    jobs.put(job);
    await done(tx);
  }

  /** Oldest first. */
  async list(): Promise<PrintJob[]> {
    const all = await wrap<PrintJob[]>(this.store("readonly").jobs.getAll());
    return all.sort((a, b) => a.createdAt.localeCompare(b.createdAt) || a.id.localeCompare(b.id));
  }

  /** Forget jobs that are over: printed (`done`) or dropped (`expired`) before `beforeIso`. Returns how many. */
  async prune(beforeIso: string): Promise<number> {
    const { tx, jobs } = this.store("readwrite");
    let removed = 0;
    const cursor = jobs.openCursor();
    cursor.onsuccess = () => {
      const c = cursor.result;
      if (!c) return;
      const j = c.value as PrintJob;
      if ((j.status === "done" || j.status === "expired") && j.createdAt < beforeIso) {
        c.delete();
        removed++;
      }
      c.continue();
    };
    await done(tx);
    return removed;
  }

  close(): void {
    this.db.close();
  }
}

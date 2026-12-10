import type {
  LocalStore,
  Mutation,
  MutationOutcome,
  NewMutation,
  RejectedMutation,
  Row,
  WriteBatch,
} from "./types";
import { DEFAULT_TABLES, PUSH_BATCH } from "./types";
import { uuidv7 } from "./uuid";

const META = "meta";
const OUTBOX = "outbox";
const REJECTED = "rejected";
const SEQ_KEY = "device_seq";

export interface IndexedDbOptions {
  /** Database name; one per device and business. */
  name: string;
  /** Bump when `tables` changes. Existing stores and their rows are kept on upgrade. */
  schemaVersion?: number;
  tables?: ReadonlyArray<string>;
  /**
   * How hard a commit waits for the disk. `strict` waits for the flush, so a power cut right after
   * "paid" does not lose the sale; `relaxed` is faster but may lose the last writes on an OS crash.
   * Default `strict`: money is never worth the milliseconds (NFR-06).
   */
  durability?: IDBTransactionDurability;
  /** For tests (fake-indexeddb). Default: the browser's. */
  factory?: IDBFactory;
}

function wrap<T>(request: IDBRequest<T>): Promise<T> {
  return new Promise((resolve, reject) => {
    request.onsuccess = () => resolve(request.result);
    request.onerror = () => reject(request.error);
  });
}

/** Resolves when the transaction is committed (not merely when its requests are queued). */
function committed(tx: IDBTransaction): Promise<void> {
  return new Promise((resolve, reject) => {
    tx.oncomplete = () => resolve();
    tx.onerror = () => reject(tx.error);
    tx.onabort = () => reject(tx.error ?? new DOMException("transaction aborted", "AbortError"));
  });
}

export async function openIndexedDbStore(options: IndexedDbOptions): Promise<LocalStore> {
  const tables = options.tables ?? DEFAULT_TABLES;
  const reserved = new Set([META, OUTBOX, REJECTED]);
  for (const t of tables) if (reserved.has(t)) throw new Error(`table name ${t} is reserved`);
  const known = new Set(tables);
  const factory = options.factory ?? indexedDB;
  const durability = options.durability ?? "strict";

  const db = await new Promise<IDBDatabase>((resolve, reject) => {
    const open = factory.open(options.name, options.schemaVersion ?? 1);
    open.onupgradeneeded = () => {
      const d = open.result;
      // Only ever add stores: an upgrade must not drop rows that were not synced yet.
      if (!d.objectStoreNames.contains(META)) d.createObjectStore(META);
      if (!d.objectStoreNames.contains(OUTBOX)) {
        d.createObjectStore(OUTBOX, { keyPath: "mutation_id" }).createIndex("device_seq", "device_seq", {
          unique: true,
        });
      }
      if (!d.objectStoreNames.contains(REJECTED))
        d.createObjectStore(REJECTED, { keyPath: "mutation.mutation_id" });
      for (const t of tables) if (!d.objectStoreNames.contains(t)) d.createObjectStore(t, { keyPath: "id" });
    };
    open.onsuccess = () => {
      // A newer app version in another tab wants to upgrade: let go of the database so it can. This
      // tab's next write then fails visibly, and the reload banner (#69) takes it to the new version.
      open.result.onversionchange = () => open.result.close();
      resolve(open.result);
    };
    open.onerror = () => reject(open.error);
    open.onblocked = () => reject(new Error("IndexedDB upgrade blocked by another tab"));
  });

  const requireTable = (table: string): void => {
    if (!known.has(table)) throw new Error(`unknown table ${table}`);
  };

  const store: LocalStore = {
    async write(batch: WriteBatch): Promise<Mutation[]> {
      const puts = batch.puts ?? [];
      const incoming = batch.mutations ?? [];
      for (const p of puts) requireTable(p.table);
      const touched = [...new Set(puts.map((p) => p.table))];
      const tx = db.transaction([META, OUTBOX, ...touched], "readwrite", { durability });
      const done = committed(tx);
      done.catch(() => {});
      try {
        const queued: Mutation[] = [];
        // The counter is read and written inside this transaction; IndexedDB runs writers on the same
        // store one after another, so two concurrent writes never share a device_seq.
        let seq = ((await wrap(tx.objectStore(META).get(SEQ_KEY))) as number | undefined) ?? 0;
        for (const p of puts) tx.objectStore(p.table).put(p.row);
        for (const m of incoming) {
          seq += 1;
          const mutation = build(m, seq);
          tx.objectStore(OUTBOX).add(mutation);
          queued.push(mutation);
        }
        if (incoming.length > 0) tx.objectStore(META).put(seq, SEQ_KEY);
        await done;
        return queued;
      } catch (error) {
        // A bad row (no id, bad table) must undo everything queued before it.
        try {
          tx.abort();
        } catch {
          // already finished or aborted
        }
        await done.catch(() => {});
        throw error;
      }
    },

    async get<T extends Row = Row>(table: string, id: string): Promise<T | undefined> {
      requireTable(table);
      const tx = db.transaction(table, "readonly");
      return (await wrap(tx.objectStore(table).get(id))) as T | undefined;
    },

    async list<T extends Row = Row>(table: string, options?: { limit?: number }): Promise<T[]> {
      requireTable(table);
      const tx = db.transaction(table, "readonly");
      return (await wrap(tx.objectStore(table).getAll(undefined, options?.limit))) as T[];
    },

    async count(table: string): Promise<number> {
      requireTable(table);
      return wrap(db.transaction(table, "readonly").objectStore(table).count());
    },

    async pendingMutations(limit: number = PUSH_BATCH): Promise<Mutation[]> {
      const index = db.transaction(OUTBOX, "readonly").objectStore(OUTBOX).index("device_seq");
      return (await wrap(index.getAll(undefined, limit))) as Mutation[];
    },

    async outboxSize(): Promise<number> {
      return wrap(db.transaction(OUTBOX, "readonly").objectStore(OUTBOX).count());
    },

    async applyOutcomes(outcomes: ReadonlyArray<MutationOutcome>): Promise<void> {
      const tx = db.transaction([OUTBOX, REJECTED], "readwrite", { durability });
      const done = committed(tx);
      const outbox = tx.objectStore(OUTBOX);
      for (const o of outcomes) {
        if (o.result === "retry") continue;
        if (o.result === "rejected") {
          const mutation = (await wrap(outbox.get(o.mutation_id))) as Mutation | undefined;
          if (!mutation) continue;
          const rejected: RejectedMutation = {
            mutation,
            code: o.code,
            message: o.message,
            rejected_at: new Date().toISOString(),
          };
          // Add to the review list first, then remove: both in this one transaction.
          tx.objectStore(REJECTED).put(rejected);
        }
        outbox.delete(o.mutation_id);
      }
      await done;
    },

    async rejectedMutations(): Promise<RejectedMutation[]> {
      return (await wrap(
        db.transaction(REJECTED, "readonly").objectStore(REJECTED).getAll(),
      )) as RejectedMutation[];
    },

    async getMeta<T = unknown>(key: string): Promise<T | undefined> {
      return (await wrap(db.transaction(META, "readonly").objectStore(META).get(key))) as T | undefined;
    },

    async setMeta(key: string, value: unknown): Promise<void> {
      if (key === SEQ_KEY) throw new Error(`${SEQ_KEY} is owned by the store`);
      const tx = db.transaction(META, "readwrite", { durability });
      tx.objectStore(META).put(value, key);
      await committed(tx);
    },

    close(): void {
      db.close();
    },
  };
  return store;
}

function build(m: NewMutation, seq: number): Mutation {
  return {
    mutation_id: m.mutation_id ?? uuidv7(),
    device_seq: seq,
    type: m.type,
    created_at: m.created_at ?? new Date().toISOString(),
    actor_id: m.actor_id,
    approved_by: m.approved_by ?? null,
    ...(m.approvals?.length ? { approvals: m.approvals } : {}),
    payload: m.payload,
  };
}

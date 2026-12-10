import type { Schemas } from "@pos/contracts";

/** A mutation as the server API defines it (docs/architecture/openapi.yaml). */
export type Mutation = Schemas["Mutation"];
export type MutationType = Mutation["type"];
export type MutationResult = NonNullable<Schemas["MutationResult"]["result"]>;
/**
 * A supervisor approval made on the device when someone with the right entered their PIN, one per
 * action (CORE-07, docs/specs/staff.md "Kontrak persetujuan"). The PIN never leaves the device.
 */
export type Approval = Schemas["Approval"];

/** A row in a local table. `id` is a UUIDv7 made on the device. */
export interface Row {
  id: string;
  [column: string]: unknown;
}

/** What a caller gives for a new mutation; the store fills the rest in the same local transaction. */
export interface NewMutation {
  type: MutationType;
  payload: Mutation["payload"];
  actor_id: string;
  approved_by?: string | null;
  /** Supervisor approvals for the actions of this mutation the actor may not do alone. */
  approvals?: Approval[];
  /** Only for tests or a replay; normally generated (UUIDv7). */
  mutation_id?: string;
  /** Only for tests; normally now. */
  created_at?: string;
}

/** Local data and its mutations are written together, or not at all. */
export interface WriteBatch {
  puts?: ReadonlyArray<{ table: string; row: Row }>;
  mutations?: ReadonlyArray<NewMutation>;
}

export interface MutationOutcome {
  mutation_id: string;
  result: MutationResult;
  code?: string;
  message?: string;
}

/** A mutation the server could not apply. Kept on the device for review; never thrown away. */
export interface RejectedMutation {
  mutation: Mutation;
  code?: string;
  message?: string;
  rejected_at: string;
}

/**
 * The one local store interface (docs/architecture/offline-sync.md section 2). IndexedDB implements it
 * in browsers; SQLite will implement it on Android. Feature code never knows which one it has.
 *
 * There is deliberately no delete: unsynced data is never removed from the device. Only the outbox
 * leaves rows, through `applyOutcomes`, and a rejected mutation moves to `rejectedMutations()`.
 */
export interface LocalStore {
  /** One local transaction: rows and mutations in, `device_seq` and ids assigned inside it. Returns the queued mutations. */
  write(batch: WriteBatch): Promise<Mutation[]>;
  get<T extends Row = Row>(table: string, id: string): Promise<T | undefined>;
  list<T extends Row = Row>(table: string, options?: { limit?: number }): Promise<T[]>;
  count(table: string): Promise<number>;

  /** Oldest first by `device_seq`, at most `limit` (server takes 200 per push). */
  pendingMutations(limit?: number): Promise<Mutation[]>;
  outboxSize(): Promise<number>;
  /** Apply server answers: applied, duplicate, needs_review leave the outbox; rejected moves to review; retry stays. */
  applyOutcomes(outcomes: ReadonlyArray<MutationOutcome>): Promise<void>;
  rejectedMutations(): Promise<RejectedMutation[]>;

  /** Small values that belong to this device (pull cursor, clock skew). */
  getMeta<T = unknown>(key: string): Promise<T | undefined>;
  setMeta(key: string, value: unknown): Promise<void>;

  close(): void;
}

/** Tables of the local store. Adding one needs a new `schemaVersion`. */
export const DEFAULT_TABLES = [
  "orders",
  "order_lines",
  "payments",
  "shifts",
  "cash_movements",
  "customers",
] as const;

export const PUSH_BATCH = 200;

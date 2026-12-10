// The client sync engine (CORE-33, docs/architecture/offline-sync.md sections 3, 4, 7).
//
//   push  the outbox, oldest first, 200 per request, until it is empty or the server stops us
//   pull  changes after the cursor until `has_more` is false (first run: bootstrap snapshot, resumable)
//
// Rules it keeps: it never deletes unsynced data; it only calls `store.applyOutcomes` with what the server
// answered; a failed network call changes nothing locally, so the next run repeats it safely (every mutation
// is idempotent by `mutation_id`). Time and sleep are injected so tests run without waiting.
import {
  backoffMs,
  CLOCK_WARN_MS,
  deriveStatus,
  STALE_QUEUE_AFTER_MS,
  STALL_AFTER_MS,
  type StatusInput,
  type SyncStatus,
} from "./status";
import { type Change, type SyncTransport, TransportError } from "./transport";
import { type LocalStore, type Mutation, PUSH_BATCH, type WriteBatch } from "./types";

const K_CURSOR = "sync.cursor";
const K_BOOTSTRAP = "sync.bootstrap";
const K_SKEW = "sync.clock_skew_ms";
const K_LAST_SYNC = "sync.last_sync_at";
const K_LOST = "sync.data_lost";

interface BootstrapState {
  page_token: string | null;
  /** Cursor from the FIRST page: changes made while the snapshot downloads are pulled afterwards (upserts are idempotent). */
  cursor: number;
}

export interface SyncEngineOptions {
  store: LocalStore;
  transport: SyncTransport;
  /** Write pulled or bootstrapped changes into local tables. Must be idempotent (the same change may arrive twice). */
  applyChanges: (changes: Change[]) => Promise<void>;
  /** Device clock in ms. Default `Date.now`. */
  now?: () => number;
  sleep?: (ms: number) => Promise<void>;
  random?: () => number;
  /** Best guess before the first request, for example `() => navigator.onLine`. Default: online. */
  isOnline?: () => boolean;
  pullLimit?: number;
  /** Pause between runs when all is well. Default 30s; `trigger()` and `setOnline(true)` skip the wait. */
  idleMs?: number;
  stallAfterMs?: number;
  clockWarnMs?: number;
  /** A waiting mutation older than this raises `staleQueue`. Default 24 hours (assumed). */
  staleAfterMs?: number;
  maxBackoffMs?: number;
}

export type SyncRun =
  | { ok: true }
  | { ok: false; error: TransportError["kind"] | "no_progress"; retryInMs: number };

export type LeaveCheck =
  | { ok: true; needsReview: number }
  | { ok: false; reason: "pending" | "offline" | "device_rejected"; pending: number };

export class SyncEngine {
  private readonly o: Required<Omit<SyncEngineOptions, "isOnline">> & Pick<SyncEngineOptions, "isOnline">;
  private online: boolean;
  private onlineSince: number | null;
  private syncing = false;
  private running: Promise<SyncRun> | null = null;
  private rerun = false;
  private lastError: TransportError["kind"] | null = null;
  private deviceRejected = false;
  private failures = 0;
  private snapshot: SyncStatus | null = null;
  private readonly listeners = new Set<(s: SyncStatus) => void>();
  private loop: { stop: boolean; woken: boolean; wake: () => void } | null = null;

  constructor(options: SyncEngineOptions) {
    this.o = {
      now: Date.now,
      sleep: (ms) => new Promise((r) => setTimeout(r, ms)),
      random: Math.random,
      pullLimit: 500,
      idleMs: 30_000,
      stallAfterMs: STALL_AFTER_MS,
      clockWarnMs: CLOCK_WARN_MS,
      staleAfterMs: STALE_QUEUE_AFTER_MS,
      maxBackoffMs: 60_000,
      ...options,
    };
    this.online = options.isOnline?.() ?? true;
    this.onlineSince = this.online ? this.o.now() : null;
  }

  // ---- status -----------------------------------------------------------------------------

  /** Last computed status; call `refresh()` first when you need it exact. */
  status(): SyncStatus | null {
    return this.snapshot;
  }

  subscribe(fn: (s: SyncStatus) => void): () => void {
    this.listeners.add(fn);
    return () => this.listeners.delete(fn);
  }

  async refresh(): Promise<SyncStatus> {
    const { store } = this.o;
    const oldest = (await store.pendingMutations(1))[0];
    const input: StatusInput = {
      pending: await store.outboxSize(),
      oldestPendingMs: oldest ? Date.parse(oldest.created_at) : null,
      needsReview: (await store.rejectedMutations()).length,
      online: this.online,
      onlineSinceMs: this.onlineSince,
      syncing: this.syncing,
      lastSyncAt: (await store.getMeta<string>(K_LAST_SYNC)) ?? null,
      lastError: this.lastError,
      deviceRejected: this.deviceRejected,
      dataLost: (await store.getMeta<boolean>(K_LOST)) === true,
      clockSkewMs: (await store.getMeta<number>(K_SKEW)) ?? 0,
      nowMs: this.o.now(),
    };
    const s = deriveStatus(input, {
      stallAfterMs: this.o.stallAfterMs,
      clockWarnMs: this.o.clockWarnMs,
      staleAfterMs: this.o.staleAfterMs,
    });
    this.snapshot = s;
    for (const fn of this.listeners) fn(s);
    return s;
  }

  /** The app reports browser online/offline events here. Going online starts a run at once. */
  setOnline(online: boolean): void {
    if (online && !this.online) this.onlineSince = this.o.now();
    if (!online) this.onlineSince = null;
    this.online = online;
    if (online) this.trigger();
    void this.refresh();
  }

  // ---- writing ------------------------------------------------------------------------------

  /** `store.write`, then push soon: "push the outbox right away when online". */
  async write(batch: WriteBatch): Promise<Mutation[]> {
    const queued = await this.o.store.write(batch);
    if (queued.length > 0) this.trigger();
    else void this.refresh();
    return queued;
  }

  /** Ask for a run now (does nothing while a run is going except to run once more after it). */
  trigger(): void {
    if (this.loop) {
      this.loop.woken = true;
      this.loop.wake();
    }
    if (this.running) this.rerun = true;
  }

  // ---- one run ------------------------------------------------------------------------------

  /** Push, then pull. One run at a time; a call during a run joins it. */
  syncNow(): Promise<SyncRun> {
    if (this.running) {
      this.rerun = true;
      return this.running;
    }
    this.running = (async () => {
      let result: SyncRun;
      do {
        this.rerun = false;
        result = await this.runOnce();
      } while (this.rerun && result.ok);
      return result;
    })().finally(() => {
      this.running = null;
    });
    return this.running;
  }

  private async runOnce(): Promise<SyncRun> {
    this.syncing = true;
    await this.refresh();
    try {
      await this.pushAll();
      await this.ensureBootstrapped();
      await this.pullAll();
      this.markOnline();
      this.failures = 0;
      this.lastError = null;
      this.deviceRejected = false;
      await this.o.store.setMeta(K_LAST_SYNC, new Date(this.o.now()).toISOString());
      return { ok: true };
    } catch (e) {
      return this.failed(e);
    } finally {
      this.syncing = false;
      await this.refresh();
    }
  }

  private failed(e: unknown): SyncRun {
    if (!(e instanceof TransportError)) throw e; // a bug or a local storage error: do not hide it as "offline"
    this.failures += 1;
    this.lastError = e.kind;
    if (e.kind === "offline") {
      this.online = false;
      this.onlineSince = null;
    } else {
      this.markOnline(); // the server answered, so we are online
    }
    if (e.kind === "auth") this.deviceRejected = true;
    const retryInMs = e.retryAfter
      ? e.retryAfter * 1000
      : backoffMs(this.failures, this.o.maxBackoffMs, this.o.random);
    return { ok: false, error: e.kind, retryInMs };
  }

  private markOnline(): void {
    if (!this.online || this.onlineSince === null) this.onlineSince = this.o.now();
    this.online = true;
  }

  // ---- push ---------------------------------------------------------------------------------

  private async pushAll(): Promise<void> {
    const { store, transport } = this.o;
    for (;;) {
      const batch = await store.pendingMutations(PUSH_BATCH);
      if (batch.length === 0) return;
      const skew = (await store.getMeta<number>(K_SKEW)) ?? 0;
      const t0 = this.o.now();
      const reply = await transport.push(batch.map((m) => correctClock(m, skew)));
      await this.learnClock(reply.server_time, t0);
      this.markOnline();
      await store.applyOutcomes(reply.results);
      // Progress is what the server answered for THIS batch, not the outbox size: a sale recorded while
      // the request was in flight grows the outbox and must not look like a stall. If every mutation of
      // the batch got `retry` or no answer, stop instead of resending the same batch in a tight loop.
      const sent = new Set(batch.map((m) => m.mutation_id));
      if (!reply.results.some((r) => sent.has(r.mutation_id) && r.result !== "retry")) {
        throw new TransportError("server", "push made no progress");
      }
    }
  }

  // ---- bootstrap and pull -------------------------------------------------------------------

  private async ensureBootstrapped(): Promise<void> {
    const { store, transport } = this.o;
    if ((await store.getMeta<number>(K_CURSOR)) !== undefined) return;
    let state = (await store.getMeta<BootstrapState | null>(K_BOOTSTRAP)) ?? null;
    for (;;) {
      const t0 = this.o.now();
      const page = await transport.bootstrap(state?.page_token ?? null);
      await this.learnClock(undefined, t0);
      await this.o.applyChanges(page.entities);
      state = { page_token: page.next_page_token, cursor: state?.cursor ?? page.cursor };
      if (page.next_page_token === null) {
        await store.setMeta(K_CURSOR, state.cursor); // commit: from now on pull continues here
        await store.setMeta(K_BOOTSTRAP, null);
        return;
      }
      await store.setMeta(K_BOOTSTRAP, state); // resume from this page if the download is cut
    }
  }

  private async pullAll(): Promise<void> {
    const { store, transport } = this.o;
    let cursor = (await store.getMeta<number>(K_CURSOR)) ?? 0;
    for (;;) {
      const t0 = this.o.now();
      const page = await transport.pull(cursor, this.o.pullLimit);
      await this.learnClock(page.server_time, t0);
      await this.o.applyChanges(page.changes); // first apply, then move the cursor: a crash repeats, never skips
      cursor = Math.max(cursor, page.cursor);
      await store.setMeta(K_CURSOR, cursor);
      if (!page.has_more) return;
    }
  }

  // ---- clock (section 7) --------------------------------------------------------------------

  /** Skew = server time minus the device clock at the middle of the request. */
  private async learnClock(serverTime: string | undefined, requestStartMs: number): Promise<void> {
    if (!serverTime) return;
    const server = Date.parse(serverTime);
    if (Number.isNaN(server)) return;
    const mid = (requestStartMs + this.o.now()) / 2;
    await this.o.store.setMeta(K_SKEW, Math.round(server - mid));
  }

  // ---- leaving, data loss ---------------------------------------------------------------------

  /**
   * CORE-33 rule 3: logout (or being revoked) is refused while data is still unsent. Tries one run first,
   * so a device that is online leaves without friction. Never deletes anything itself.
   */
  async canLeave(): Promise<LeaveCheck> {
    if ((await this.o.store.outboxSize()) > 0) await this.syncNow();
    const status = await this.refresh();
    if (status.pending === 0) return { ok: true, needsReview: status.needsReview };
    const reason = !status.online ? "offline" : status.deviceRejected ? "device_rejected" : "pending";
    return { ok: false, reason, pending: status.pending };
  }

  /**
   * Call when `checkLocalData` says `lost`: the browser threw the database away. Forgets the cursor so the
   * next run downloads the snapshot again, and raises `dataLost` so the screen says so out loud.
   */
  async reportDatabaseLost(): Promise<void> {
    await this.o.store.setMeta(K_CURSOR, undefined);
    await this.o.store.setMeta(K_BOOTSTRAP, null);
    await this.o.store.setMeta(K_LOST, true);
    this.trigger();
    await this.refresh();
  }

  /** True once a snapshot was downloaded completely: from then on only pulls run. */
  async hasBootstrapped(): Promise<boolean> {
    return (await this.o.store.getMeta<number>(K_CURSOR)) !== undefined;
  }

  /**
   * Download the snapshot again at the next run. For a device that was bootstrapped by an older app version and
   * is missing something the snapshot carries (an entity the app did not store then). Unlike `reportDatabaseLost`
   * it says nothing to the user, and nothing is deleted: the outbox stays, and `applyChanges` is idempotent.
   *
   * The old cursor is kept as the one to continue from once the snapshot is in. The snapshot holds only what is
   * alive now (active staff, products not archived), so an archive or a removal since the last sync is not in it
   * and arrives only through the pull from the old cursor.
   */
  async rebootstrap(): Promise<void> {
    const cursor = await this.o.store.getMeta<number>(K_CURSOR);
    if (cursor === undefined) return; // no snapshot was committed: the run that is due (or half done) downloads it
    // Keep the old cursor first: a crash between the two writes must not lose it.
    await this.o.store.setMeta(K_BOOTSTRAP, { page_token: null, cursor } satisfies BootstrapState);
    await this.o.store.setMeta(K_CURSOR, undefined);
    this.trigger();
  }

  /** The user read the "local data lost" message. */
  async acknowledgeDataLost(): Promise<void> {
    await this.o.store.setMeta(K_LOST, false);
    await this.refresh();
  }

  // ---- background loop ------------------------------------------------------------------------

  /** Run now, then again after `idleMs` (or the retry delay after a failure), or sooner on `trigger()`. */
  start(): void {
    if (this.loop) return;
    const loop = { stop: false, woken: false, wake: () => {} };
    this.loop = loop;
    void (async () => {
      while (!loop.stop) {
        const result = await this.syncNow().catch(() => ({ ok: false, retryInMs: this.o.idleMs }) as const);
        if (loop.stop) break;
        const wait = result.ok ? this.o.idleMs : Math.max(result.retryInMs, 250);
        if (!loop.woken) await Promise.race([this.o.sleep(wait), new Promise<void>((r) => (loop.wake = r))]);
        loop.woken = false;
      }
    })();
  }

  stop(): void {
    if (this.loop) {
      this.loop.stop = true;
      this.loop.wake();
    }
    this.loop = null;
  }
}

/** Send `created_at` as server time (device time plus the last known skew). The stored mutation is untouched. */
function correctClock(m: Mutation, skewMs: number): Mutation {
  if (!skewMs) return m;
  const t = Date.parse(m.created_at);
  return Number.isNaN(t) ? m : { ...m, created_at: new Date(t + skewMs).toISOString() };
}

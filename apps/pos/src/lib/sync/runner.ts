// Starts the sync engine for a paired device and wires it to the cashier screen:
//   - changes that arrive (catalog, staff) are written by `applyChanges`, then the screen reads them again;
//   - a 401 or 403 from any call means the device was revoked: mark it, stop, tell the screen;
//   - browser online/offline events go to the engine; `kick()` runs a sync soon (after a payment).
// Sales and shifts are already in the outbox from the cashier's own write; this only sends them.

import {
  type LocalStore,
  SyncEngine,
  type SyncEngineOptions,
  type SyncStatus,
  type SyncTransport,
  TransportError,
} from "@pos/sync";
import { META } from "../cashier/repository";
import { deviceState, markRevoked, readToken } from "../device/storage";
import { MODULE_DATA_VERSION } from "../modules/module-tables";
import { applyChanges } from "./apply";

/** Set once a tablet asked for the snapshot again because it had none of the business settings (#145). */
export const META_SETTINGS_REBOOTSTRAP = "sync.settings_rebootstrap";

/**
 * The snapshot version this app's local tables were last filled from. A release that adds entities (a module's
 * rows, the module switch) creates empty tables on a tablet that already has a cursor, and a pull only carries
 * changes after the cursor, so the new rows would never arrive. Bump `MODULE_DATA_VERSION`
 * (modules/module-tables.ts) whenever an entity is added; each tablet then asks for the snapshot once more.
 */
export const META_DATA_VERSION = "sync.data_version";

export interface SyncRunnerOptions {
  store: LocalStore;
  transport: SyncTransport;
  /** New catalog or staff rows are in the store. Never throws into the engine. */
  onChanged: () => void | Promise<void>;
  /** The server stopped accepting this device; the revoked mark is already saved. */
  onRevoked: () => void | Promise<void>;
  now?: () => Date;
  engine?: Partial<SyncEngineOptions>;
}

export class SyncRunner {
  readonly engine: SyncEngine;
  private revoked = false;
  private stopped = false;

  constructor(private readonly o: SyncRunnerOptions) {
    const now = o.now ?? (() => new Date());
    this.engine = new SyncEngine({
      store: o.store,
      transport: this.guard(o.transport),
      applyChanges: async (changes) => {
        const { written } = await applyChanges(o.store, changes, now);
        if (written > 0) await this.notify(o.onChanged);
      },
      now: () => now().getTime(),
      ...o.engine,
    });
  }

  /** A refused token ends the run for good: mark the device, stop the loop, tell the screen once. */
  private guard(inner: SyncTransport): SyncTransport {
    const watch = async <T>(run: () => Promise<T>): Promise<T> => {
      try {
        return await run();
      } catch (e) {
        if (e instanceof TransportError && e.kind === "auth") await this.revoke();
        throw e;
      }
    };
    return {
      push: (m) => watch(() => inner.push(m)),
      pull: (c, l) => watch(() => inner.pull(c, l)),
      bootstrap: (p) => watch(() => inner.bootstrap(p)),
    };
  }

  private async revoke(): Promise<void> {
    if (this.revoked) return;
    this.revoked = true;
    this.engine.stop();
    try {
      await markRevoked(this.o.store, (this.o.now ?? (() => new Date()))());
    } finally {
      await this.notify(this.o.onRevoked);
    }
  }

  private async notify(fn: () => void | Promise<void>): Promise<void> {
    try {
      await fn();
    } catch {
      // The screen failing to refresh must not stop sync.
    }
  }

  start(): void {
    this.stopped = false;
    void this.prepare().finally(() => {
      if (!this.stopped && !this.revoked) this.engine.start();
    });
  }

  stop(): void {
    this.stopped = true;
    this.engine.stop();
  }

  /**
   * A tablet that was bootstrapped before the app stored the business settings has a cursor but no settings, and
   * a pull only carries changes after the cursor: it would wait for them forever (#145). Ask for the snapshot once
   * more. Once only: a server that really has no settings must not make the tablet download it at every start.
   */
  private async prepare(): Promise<void> {
    try {
      const { store } = this.o;
      if (!(await this.engine.hasBootstrapped())) {
        // The first run downloads the snapshot anyway, and it has everything this app knows.
        await store.setMeta(META_DATA_VERSION, MODULE_DATA_VERSION);
        return;
      }
      const settings = await store.getMeta<{ tax_rate_bp?: unknown }>(META.settings);
      const needSettings =
        !(settings && Number.isSafeInteger(settings.tax_rate_bp)) &&
        (await store.getMeta<boolean>(META_SETTINGS_REBOOTSTRAP)) !== true;
      const needData = ((await store.getMeta<number>(META_DATA_VERSION)) ?? 0) < MODULE_DATA_VERSION;
      if (!needSettings && !needData) return;
      await this.engine.rebootstrap();
      if (needSettings) await store.setMeta(META_SETTINGS_REBOOTSTRAP, true);
      await store.setMeta(META_DATA_VERSION, MODULE_DATA_VERSION);
    } catch {
      // A failed read must not keep sync from starting.
    }
  }

  /** Send soon, for example right after a payment. */
  kick(): void {
    if (!this.revoked) this.engine.trigger();
  }

  setOnline(online: boolean): void {
    if (!this.revoked) this.engine.setOnline(online);
  }

  subscribe(fn: (s: SyncStatus) => void): () => void {
    return this.engine.subscribe(fn);
  }
}

/**
 * A runner only for a device that is paired, not revoked, and has a token. Anything else (the demo build, an
 * unpaired tablet) has nothing to sync with, and no runner is made.
 */
export async function createSyncRunner(
  options: Omit<SyncRunnerOptions, "transport">,
  makeTransport: () => SyncTransport,
): Promise<SyncRunner | null> {
  if ((await deviceState(options.store)) !== "paired") return null;
  if (!(await readToken(options.store))) return null;
  return new SyncRunner({ ...options, transport: makeTransport() });
}

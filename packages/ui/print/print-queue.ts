// Print queue: receipt and drawer jobs that survive a dead printer, so a failed print never touches the
// sale (CORE-21 rule 5, docs/architecture/devices-and-printing.md 4.2).
// The queue only talks to a PrintTransport and a JobStore. Where jobs are persisted (IndexedDB) and which
// transport is live are wired by the app; the mock printer works for both here.
//
// Rules the tests pin:
// - Enqueue is idempotent per key, so a double tap or a re-run of the payment step adds nothing.
// - The drawer is its own job, so retrying a failed receipt never pulses the drawer a second time.
// - A failed job stops the run: later jobs stay queued and keep their order.
// - A drawer pulse only means "now": it is dropped (status "expired", recorded) when it is older than
//   `drawerTtlMs`, when a newer sale arrives, or when the run stops on a failure. Retry never reopens an
//   old drawer, so a printer coming back cannot open the drawer by itself for sales long gone.
// - Print order: the sale being served right now (`current`, set by the newest planPayment) prints first,
//   then the old queue from oldest to newest. Old receipts never open the drawer (see above).
// - A retry resends the whole job (every job starts with ESC @), never the second half of one.

import { DRAWER_PULSE, EscPosBuilder } from "./escpos";
import { type ReceiptData, type RenderOptions, renderReceipt } from "./receipt";
import { PrintError, type PrintErrorCode, type PrintTransport } from "./transport";

export type JobKind = "receipt" | "drawer";
/** `expired`: a drawer pulse that is no longer "now". It is recorded, never printed. */
export type JobStatus = "queued" | "printing" | "done" | "failed" | "expired";

export interface PrintJob {
  id: string;
  /** Unique per intent, e.g. `receipt:<orderId>` or `drawer:<orderId>`. */
  key: string;
  kind: JobKind;
  orderId: string;
  status: JobStatus;
  /** Complete ESC/POS bytes, starting with ESC @. */
  bytes: Uint8Array;
  attempts: number;
  createdAt: string;
  copy: boolean;
  /** The sale being served right now: runs before older jobs. Only the newest planPayment holds it. */
  current?: boolean;
  lastError?: { code: PrintErrorCode; message: string; bytesAccepted: number };
}

/** Persistence seam. The app backs it with IndexedDB; tests use MemoryJobStore. */
export interface JobStore {
  get(id: string): Promise<PrintJob | undefined>;
  getByKey(key: string): Promise<PrintJob | undefined>;
  put(job: PrintJob): Promise<void>;
  /** Oldest first. */
  list(): Promise<PrintJob[]>;
}

export class MemoryJobStore implements JobStore {
  private jobs = new Map<string, PrintJob>();
  async get(id: string): Promise<PrintJob | undefined> {
    return this.jobs.get(id);
  }
  async getByKey(key: string): Promise<PrintJob | undefined> {
    return [...this.jobs.values()].find((j) => j.key === key);
  }
  async put(job: PrintJob): Promise<void> {
    this.jobs.set(job.id, { ...job });
  }
  async list(): Promise<PrintJob[]> {
    return [...this.jobs.values()].sort(
      (a, b) => a.createdAt.localeCompare(b.createdAt) || a.id.localeCompare(b.id),
    );
  }
}

export interface PrintQueueOptions {
  store: JobStore;
  /** The live printer, or undefined when none is chosen (jobs then fail as `offline`). */
  transport: () => PrintTransport | undefined;
  now?: () => string;
  newId?: () => string;
  /** How long a drawer pulse stays valid after the sale. Default 60 s. */
  drawerTtlMs?: number;
}

export type Tender = "cash" | "other";

export interface PaymentPrintPlan {
  orderId: string;
  tender: Tender;
  receipt: ReceiptData;
  render: RenderOptions;
}

export class PrintQueue {
  private readonly store: JobStore;
  private readonly transport: () => PrintTransport | undefined;
  private readonly now: () => string;
  private readonly newId: () => string;
  private readonly drawerTtlMs: number;
  private running: Promise<void> | undefined;
  private seq = 0;

  constructor(o: PrintQueueOptions) {
    this.store = o.store;
    this.transport = o.transport;
    this.now = o.now ?? (() => new Date().toISOString());
    this.drawerTtlMs = o.drawerTtlMs ?? 60_000;
    this.newId = o.newId ?? (() => `job-${Date.now().toString(36)}-${(this.seq++).toString(36)}`);
  }

  /** The bytes that open the drawer: ESC @ then the pulse. */
  static drawerBytes(): Uint8Array {
    return Uint8Array.from([...new EscPosBuilder().init().build(), ...DRAWER_PULSE]);
  }

  private async add(
    key: string,
    kind: JobKind,
    orderId: string,
    bytes: Uint8Array,
    copy: boolean,
    current = false,
  ): Promise<PrintJob> {
    const existing = await this.store.getByKey(key);
    if (existing) return existing;
    const job: PrintJob = {
      id: this.newId(),
      key,
      kind,
      orderId,
      status: "queued",
      bytes,
      attempts: 0,
      createdAt: this.now(),
      copy,
      ...(current ? { current: true } : {}),
    };
    await this.store.put(job);
    return job;
  }

  /**
   * After a payment: queue the drawer (cash only) and then the receipt. Safe to call twice for the same
   * order. Does not print; call `drain()` (do not await it inside the sale transaction).
   */
  async planPayment(plan: PaymentPrintPlan): Promise<PrintJob[]> {
    const jobs: PrintJob[] = [];
    if (!(await this.store.getByKey(`receipt:${plan.orderId}`))) {
      // a newer sale is now the one being served: older jobs lose the front place but keep their order
      for (const j of await this.store.list()) if (j.current) await this.store.put({ ...j, current: false });
    }
    await this.expireDrawers((j) => j.orderId !== plan.orderId); // a newer sale makes older pulses stale
    if (plan.tender === "cash") {
      jobs.push(
        await this.add(
          `drawer:${plan.orderId}`,
          "drawer",
          plan.orderId,
          PrintQueue.drawerBytes(),
          false,
          true,
        ),
      );
    }
    jobs.push(
      await this.add(
        `receipt:${plan.orderId}`,
        "receipt",
        plan.orderId,
        renderReceipt(plan.receipt, plan.render),
        false,
        true,
      ),
    );
    return jobs;
  }

  /** Reprint from history: a new "SALINAN" job each time, never the drawer. */
  async reprint(orderId: string, receipt: ReceiptData, render: RenderOptions): Promise<PrintJob> {
    const copies = (await this.store.list()).filter((j) => j.orderId === orderId && j.copy).length;
    return this.add(
      `receipt:${orderId}:copy:${copies + 1}`,
      "receipt",
      orderId,
      renderReceipt(receipt, { ...render, copy: true }),
      true,
    );
  }

  /**
   * A document that is not a sale receipt (a refund, CORE-24): printed once under its own key, never the drawer.
   * Asking again with the same key returns the job already there.
   */
  async printDocument(
    key: string,
    orderId: string,
    receipt: ReceiptData,
    render: RenderOptions,
  ): Promise<PrintJob> {
    return this.add(`doc:${key}`, "receipt", orderId, renderReceipt(receipt, render), false);
  }

  /** Manual drawer open (no sale). The caller supplies a unique key, e.g. the cash movement id. */
  async openDrawer(key: string, orderId = ""): Promise<PrintJob> {
    return this.add(`drawer:${key}`, "drawer", orderId, PrintQueue.drawerBytes(), false);
  }

  /** Drop unprinted drawer pulses that match; they stay in the store as `expired` for the record. */
  private async expireDrawers(match: (j: PrintJob) => boolean = () => true): Promise<void> {
    for (const j of await this.store.list()) {
      if (j.kind === "drawer" && (j.status === "queued" || j.status === "failed") && match(j)) {
        await this.store.put({ ...j, status: "expired" });
      }
    }
  }

  private isStale(j: PrintJob): boolean {
    return j.kind === "drawer" && Date.parse(this.now()) - Date.parse(j.createdAt) > this.drawerTtlMs;
  }

  /** Drawer pulses that were dropped, for the log. */
  async expiredDrawers(): Promise<PrintJob[]> {
    return (await this.store.list()).filter((j) => j.kind === "drawer" && j.status === "expired");
  }

  /** After an app restart: a job left "printing" did not finish, so it is queued again from the start. */
  async recover(): Promise<void> {
    for (const j of await this.store.list())
      if (j.status === "printing") await this.store.put({ ...j, status: "queued" });
  }

  /** Jobs that did not print, oldest first: what "Struk belum tercetak" is built from. */
  async unprinted(orderId?: string): Promise<PrintJob[]> {
    return (await this.store.list()).filter(
      (j) =>
        j.status !== "done" && j.status !== "expired" && (orderId === undefined || j.orderId === orderId),
    );
  }

  /** "Ulangi": make a failed job runnable again, then run. Resolves when the run ends. */
  async retry(id: string): Promise<PrintJob | undefined> {
    const j = await this.store.get(id);
    if (j && this.isStale(j)) await this.store.put({ ...j, status: "expired" });
    else if (j && j.status === "failed") await this.store.put({ ...j, status: "queued" });
    await this.drain();
    return this.store.get(id);
  }

  async retryAll(): Promise<void> {
    for (const j of await this.store.list())
      if (j.status === "failed") await this.store.put({ ...j, status: "queued" });
    await this.drain();
  }

  /** Print queued jobs in order until one fails. Concurrent calls share one run. */
  drain(): Promise<void> {
    this.running ??= this.run().finally(() => {
      this.running = undefined;
    });
    return this.running;
  }

  private async run(): Promise<void> {
    for (;;) {
      const queued = (await this.store.list()).filter((j) => j.status === "queued"); // oldest first
      const next = queued.find((j) => j.current) ?? queued[0];
      if (!next) return;
      if (this.isStale(next)) {
        await this.store.put({ ...next, status: "expired" });
        continue;
      }
      const job = { ...next, status: "printing" as JobStatus, attempts: next.attempts + 1 };
      await this.store.put(job);
      try {
        const t = this.transport();
        if (!t) throw new PrintError("offline", "Printer belum dipilih");
        await t.write(job.bytes);
        await this.store.put({ ...job, status: "done", lastError: undefined });
      } catch (e) {
        const err =
          e instanceof PrintError ? e : new PrintError("io", e instanceof Error ? e.message : String(e));
        await this.store.put({
          ...job,
          status: "failed",
          lastError: { code: err.code, message: err.message, bytesAccepted: err.bytesAccepted },
        });
        // waiting pulses would fire late; the failed one may still be retried inside the window
        await this.expireDrawers((j) => j.status === "queued");
        return;
      }
    }
  }
}

// What the cashier screen knows about printing, with no Svelte in it. It wraps the one `PrintQueue` of the app
// (print order, drawer rules and retries are decided there, in @pos/ui/print) and turns its jobs into the few
// facts a screen shows: did this receipt print, did the drawer open, how many receipts are still waiting.
//
// A print failure never reaches the sale: every call here swallows errors and reports them as state.

import type { JobStore, PaperWidth, PrintJob, PrintQueue, ReceiptData } from "@pos/ui/print";
import { autoPrint, buildReceipt, paperOf, type SaleForPrint } from "./receipt";

/** `off`: nothing was queued (auto print is switched off, or queueing itself failed). */
export type ReceiptStatus = "off" | "printing" | "done" | "failed";
/** `expired`: the drawer did not open by itself and the cashier must open it by hand. */
export type DrawerStatus = "none" | "pending" | "done" | "expired";
export type PrintFailure = "no_printer" | "offline" | "io" | "unsupported" | "unknown";

export interface OrderPrint {
  receipt: ReceiptStatus;
  /** The job to repeat with "Ulangi", when there is one. */
  receiptJobId?: string;
  failure?: PrintFailure;
  drawer: DrawerStatus;
}

export interface PrintState {
  orders: Readonly<Record<string, OrderPrint>>;
  /** Receipts that are not on paper and not on their way: "Struk belum tercetak". */
  unprinted: number;
  /** False until a printer is chosen; jobs then wait and fail as "Printer belum dipilih". */
  hasPrinter: boolean;
}

const EMPTY: PrintState = { orders: {}, unprinted: 0, hasPrinter: false };
/** Printed and dropped jobs are forgotten after this long. */
export const KEEP_MS = 3 * 24 * 60 * 60 * 1000;
/** Same window as the queue's drawer rule (CORE-16): a pulse older than this is never sent. */
export const DRAWER_TTL_MS = 60_000;

export interface PrintServiceOptions {
  store: JobStore & { prune?: (beforeIso: string) => Promise<number> };
  queue: PrintQueue;
  hasPrinter: () => boolean;
  now?: () => Date;
}

export class PrintService {
  private state: PrintState = EMPTY;
  private readonly listeners = new Set<(s: PrintState) => void>();
  private readonly inputs = new Map<string, SaleForPrint>();
  private readonly planFailed = new Set<string>();
  private logo: ReceiptData["logo"] | undefined;
  private draining = 0;
  private closed = false;
  private readonly store: PrintServiceOptions["store"];
  private readonly queue: PrintQueue;
  private readonly hasPrinter: () => boolean;
  private readonly now: () => Date;

  constructor(o: PrintServiceOptions) {
    this.store = o.store;
    this.queue = o.queue;
    this.hasPrinter = o.hasPrinter;
    this.now = o.now ?? (() => new Date());
  }

  snapshot(): PrintState {
    return this.state;
  }

  /** True after `stop()`. The transport of the app reads it, so nothing goes to the printer from a tab that lost its lease. */
  get stopped(): boolean {
    return this.closed;
  }

  /**
   * This tab is not the active cashier any more (#132): no more recovering or printing from here. A receipt
   * queued after this stays in the shared job store for the active tab. A job already on its way ends by itself.
   */
  stop(): void {
    this.closed = true;
  }

  subscribe(fn: (s: PrintState) => void): () => void {
    this.listeners.add(fn);
    return () => this.listeners.delete(fn);
  }

  /** After an app start: jobs left "printing" go back to the queue, old finished ones are forgotten, the rest runs. */
  async start(): Promise<void> {
    if (this.closed) return;
    try {
      await this.queue.recover();
      await this.store.prune?.(new Date(this.now().getTime() - KEEP_MS).toISOString());
      await this.refresh();
      await this.run(() => this.queue.drain());
    } catch {
      // A broken job store must not stop the cashier; the state stays as it is.
    }
  }

  /**
   * After a payment: queue the drawer pulse and the receipt, then print. Not awaited by the payment (the sale
   * is already saved); never throws.
   */
  async printSale(input: SaleForPrint): Promise<void> {
    const orderId = input.sale.order_id;
    this.inputs.set(orderId, input);
    try {
      if (autoPrint(input.settings)) await this.plan(input);
      else await this.queue.openDrawer(orderId, orderId); // the drawer rule is CORE-16, not the printing switch
      await this.refresh();
      await this.run(() => this.queue.drain());
    } catch {
      this.planFailed.add(orderId);
      await this.refresh();
    }
  }

  /** "Cetak struk" when auto print is off, or after queueing failed. Repeating it never queues a second receipt. */
  async printNow(orderId: string): Promise<void> {
    const input = this.inputs.get(orderId);
    if (!input) return;
    try {
      this.planFailed.delete(orderId);
      await this.plan(input);
      await this.refresh();
      await this.run(() => this.queue.drain());
    } catch {
      this.planFailed.add(orderId);
      await this.refresh();
    }
  }

  /** The logo bitmap for the receipts printed from now on (PAR-01); null removes it. */
  setLogo(logo: ReceiptData["logo"] | null): void {
    this.logo = logo ?? undefined;
  }

  /** A second paper copy of a paid order, marked "SALINAN". */
  async copy(orderId: string): Promise<void> {
    const input = this.inputs.get(orderId);
    if (!input) return;
    try {
      await this.queue.reprint(orderId, buildReceipt({ ...input, logo: this.logo }), {
        paper: paperOf(input.settings),
      });
      await this.refresh();
      await this.run(() => this.queue.drain());
    } catch {
      await this.refresh();
    }
  }

  /** Reprint from the history (CORE-34 rule 3): a stored order's receipt, marked "SALINAN", never the drawer. */
  async reprint(orderId: string, receipt: ReceiptData, paper: PaperWidth): Promise<boolean> {
    if (this.closed) return false;
    try {
      await this.queue.reprint(orderId, receipt, { paper });
      await this.refresh();
      await this.run(() => this.queue.drain());
      return true;
    } catch {
      await this.refresh();
      return false;
    }
  }

  /** A refund slip (CORE-24), marked "REFUND"; printed once per refund id, never the drawer. */
  printRefund(refundId: string, receipt: ReceiptData, paper: PaperWidth): Promise<boolean> {
    return this.printSlip(`refund:${refundId}`, refundId, receipt, paper);
  }

  /** Cash taken outside a sale (a kasbon repayment): the drawer opens once per key, like a cash sale. */
  async openDrawer(key: string): Promise<void> {
    if (this.closed) return;
    try {
      await this.queue.openDrawer(key);
      await this.run(() => this.queue.drain());
    } catch {
      await this.refresh();
    }
  }

  /** Any slip that is not a sale (refund, part payment, kasbon repayment): once per key, never the drawer. */
  async printSlip(key: string, id: string, receipt: ReceiptData, paper: PaperWidth): Promise<boolean> {
    if (this.closed) return false;
    try {
      await this.queue.printDocument(key, id, receipt, { paper });
      await this.refresh();
      await this.run(() => this.queue.drain());
      return true;
    } catch {
      await this.refresh();
      return false;
    }
  }

  /** "Ulangi" on one receipt. A drawer pulse that failed less than a minute ago goes first, so it opens now. */
  async retry(jobId: string): Promise<void> {
    try {
      const receipt = await this.store.get(jobId);
      const drawer = receipt ? await this.store.getByKey(`drawer:${receipt.orderId}`) : undefined;
      await this.run(async () => {
        if (drawer?.status === "failed") await this.queue.retry(drawer.id);
        await this.queue.retry(jobId);
      });
    } catch {
      await this.refresh();
    }
  }

  /** "Ulangi" for everything that is waiting, oldest first. */
  async retryAll(): Promise<void> {
    try {
      await this.run(() => this.queue.retryAll());
    } catch {
      await this.refresh();
    }
  }

  private plan(input: SaleForPrint): Promise<PrintJob[]> {
    return this.queue.planPayment({
      orderId: input.sale.order_id,
      tender: "cash",
      receipt: buildReceipt({ ...input, logo: this.logo }),
      render: { paper: paperOf(input.settings) },
    });
  }

  private async run(job: () => Promise<void>): Promise<void> {
    // A sale that finished just as the lease moved is still queued (the new tab shows it as waiting), not printed here.
    if (this.closed) return;
    this.draining++;
    try {
      const running = job().catch(() => undefined); // the queue records print errors itself
      await this.refresh(); // shows "printing" while the bytes go out
      await running;
    } finally {
      this.draining--;
      await this.refresh();
    }
  }

  /** Read the jobs again and tell the screen. */
  async refresh(): Promise<void> {
    const jobs = await this.store.list();
    const orders: Record<string, OrderPrint> = {};
    for (const orderId of this.inputs.keys()) orders[orderId] = this.view(orderId, jobs);
    const waiting = jobs.filter(
      (j) =>
        j.kind === "receipt" &&
        (j.status === "failed" || (j.status === "queued" && this.draining === 0)) &&
        !j.copy,
    );
    this.state = { orders, unprinted: waiting.length, hasPrinter: this.hasPrinter() };
    for (const fn of this.listeners) fn(this.state);
  }

  private stale(job: PrintJob): boolean {
    return this.now().getTime() - Date.parse(job.createdAt) > DRAWER_TTL_MS;
  }

  private view(orderId: string, jobs: PrintJob[]): OrderPrint {
    const receipt = jobs.find((j) => j.key === `receipt:${orderId}`);
    const drawer = jobs.find((j) => j.key === `drawer:${orderId}`);
    const drawerStatus: DrawerStatus = !drawer
      ? "none"
      : drawer.status === "done"
        ? "done"
        : drawer.status === "queued" || drawer.status === "printing"
          ? "pending"
          : drawer.status === "failed" && !this.stale(drawer)
            ? "pending" // failed, but still inside the window: Ulangi can open it
            : "expired"; // dropped by the queue, or too old: it is never sent late
    if (!receipt) {
      return {
        receipt: this.planFailed.has(orderId) ? "failed" : "off",
        ...(this.planFailed.has(orderId) ? { failure: "unknown" as const } : {}),
        drawer: drawerStatus,
      };
    }
    if (receipt.status === "done") return { receipt: "done", receiptJobId: receipt.id, drawer: drawerStatus };
    const running = receipt.status === "printing" || (receipt.status === "queued" && this.draining > 0);
    if (running) return { receipt: "printing", receiptJobId: receipt.id, drawer: drawerStatus };
    // The run stops at the first failure, so a receipt behind a failed drawer pulse has no error of its own.
    const code = (receipt.lastError ?? drawer?.lastError)?.code;
    const failure: PrintFailure = !this.hasPrinter()
      ? "no_printer"
      : code === "offline" || code === "io" || code === "unsupported"
        ? code
        : "unknown";
    return { receipt: "failed", receiptJobId: receipt.id, failure, drawer: drawerStatus };
  }
}

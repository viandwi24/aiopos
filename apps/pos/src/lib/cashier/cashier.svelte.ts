// Svelte side of the cashier: opens the local store, runs the engine, and mirrors its state into a rune.
// All rules live in engine.ts and print/printing.ts; this file has none.

import { receiptUrl } from "@pos/contracts";
import { OPEN_ORDER_CLAIM_RENEW_MS, type SyncStatus, uuidv7 } from "@pos/sync";
import { PrintQueue, type PrintTransport } from "@pos/ui/print";
import { API_BASE_URL } from "../api/base-url";
import { makeDisplayApi } from "../api/display";
import { type ImageLoader, makeImageLoader } from "../api/images";
import { type ClaimAnswer, type ClaimClient, makeClaimClient } from "../api/open-orders";
import { makeIntentApi } from "../api/payment-intents";
import { DeviceStream, type StreamEvent, type StreamState } from "../api/stream";
import { makeSyncTransport } from "../api/sync-transport";
import { WEB_BASE_URL } from "../api/web-url";
import { readToken } from "../device/storage";
import { syncRegistry } from "../modules/active";
import { registry } from "../modules/index";
import { DisplayFeed } from "../roles/display-feed";
import { createSyncRunner, type SyncRunner } from "../sync/runner";
import { CashierEngine, type CashierState } from "./engine";
import { IdleLock } from "./idle";
import { setModuleHost } from "./module-host.svelte";
import { BillRepository, noticesFrom } from "./openbill-repo";
import { PinLogin } from "./pin/login";
import { createPinVerifier } from "./pin/worker-client";
import type { DemoPrinter } from "./print/demo-printer";
import { IdbJobStore } from "./print/job-store";
import { loadLogoBitmap } from "./print/logo";
import { PrintService, type PrintState } from "./print/printing";
import { paperOf } from "./print/receipt";
import { partReceipt } from "./print/slips";
import { QRIS_EVENT, QrisFlow } from "./qris";
import { browserLocks, CashierRepository } from "./repository";
import { openCashierStore } from "./store";

export class Cashier {
  state = $state.raw<CashierState>(undefined as unknown as CashierState);
  printState = $state.raw<PrintState>(undefined as unknown as PrintState);
  /** Null while the device has nothing to sync with (demo build, not paired). */
  syncState = $state.raw<SyncStatus | null>(null);
  /** The live channel (SSE, US-144): `live` while open bills arrive within seconds, else the next pull brings them. */
  liveState = $state<StreamState>("off");
  readonly engine: CashierEngine;
  readonly print: PrintService;
  /** Only in a build with VITE_POS_DEMO=1 or VITE_POS_PRINTER_SIM=1. */
  readonly demoPrinter: DemoPrinter | null;
  readonly idle: IdleLock;
  private runner: SyncRunner | null = null;
  /** Dynamic QRIS (CORE-17); null while the device has no connection to the server (demo build, not paired). */
  qris: QrisFlow | null = null;
  /** What the customer display of the outlet shows (PKG-02); null while the device has no connection. */
  feed: DisplayFeed | null = null;
  /** Product photo thumbnails (PAR-01); null until the device is paired. */
  images: ImageLoader | null = null;
  private stream: DeviceStream | null = null;
  private claims: ClaimClient | null = null;
  private held: { id: string; timer: ReturnType<typeof setInterval> } | null = null;

  constructor(
    engine: CashierEngine,
    print: PrintService,
    demoPrinter: DemoPrinter | null = null,
    idle: IdleLock = new IdleLock({ onIdle: () => engine.lock("idle") }),
  ) {
    this.engine = engine;
    this.print = print;
    this.demoPrinter = demoPrinter;
    this.idle = idle;
    this.state = engine.snapshot();
    this.printState = print.snapshot();
    engine.subscribe((s) => {
      const was = this.state.status === "ready";
      this.state = s;
      this.feed?.setCart(s.cart);
      // Counting idle time makes sense only while a sale screen is up.
      if (s.status === "ready" && !was) this.idle.start();
      else if (s.status !== "ready" && was) this.idle.stop();
    });
    print.subscribe((s) => {
      this.printState = s;
    });
    if (this.state.status === "ready") this.idle.start();
  }

  /** Sync belongs to this object for as long as the screen lives. */
  /** Follows the logo setting: loads its bitmap for the printer, or drops it (PAR-01). */
  async useLogo(fileId: string | null): Promise<void> {
    const bitmap = fileId && this.images ? await loadLogoBitmap(this.images, fileId) : null;
    this.print.setLogo(bitmap);
  }

  attachSync(runner: SyncRunner): void {
    this.runner = runner;
    runner.subscribe((s) => {
      this.syncState = s;
    });
    runner.start();
  }

  /** The live channel and the open-bill holds; only for a paired device (same token as sync). */
  attachLive(stream: DeviceStream, claims: ClaimClient): void {
    this.stream = stream;
    this.claims = claims;
    stream.start();
  }

  /** A stream event is only a signal (openapi `/stream`): pull, or note who holds a bill now. */
  onStreamEvent(e: StreamEvent): void {
    if (e.event === QRIS_EVENT) this.qris?.onStreamEvent(e);
    if (e.event === "display.hello") this.feed?.republish();
    if (e.event === "ready" || e.event === "change") this.kick();
    if (e.event === "open_order.claim" && e.data && typeof e.data === "object") {
      const d = e.data as Record<string, unknown>;
      if (typeof d.order_id !== "string") return;
      const claim =
        typeof d.device_id === "string" && d.device_id !== ""
          ? {
              device_id: d.device_id,
              device_code: String(d.device_code ?? ""),
              expires_at: String(d.expires_at ?? ""),
            }
          : null;
      void this.engine.claimChanged(d.order_id, claim);
    }
  }

  /** Ask for the hold now (before paying); null when there is no answer. */
  async claimBill(orderId: string): Promise<ClaimAnswer | "gone" | null> {
    if (!this.claims) return null;
    const answer = await this.claims.claim(orderId);
    if (answer === "gone") this.kick();
    else if (answer) {
      const { device_id, device_code, expires_at } = answer;
      await this.engine.claimChanged(orderId, { device_id, device_code, expires_at });
    }
    return answer;
  }

  /** An open bill is on screen: take the hold and renew it every minute while it stays (CORE-14 rule 5). */
  holdBill(orderId: string): void {
    this.releaseBill();
    if (!this.claims) return;
    const timer = setInterval(() => void this.claimBill(orderId), OPEN_ORDER_CLAIM_RENEW_MS);
    this.held = { id: orderId, timer };
    void this.claimBill(orderId);
  }

  /** The bill left the screen: stop renewing and give the hold back. */
  releaseBill(orderId?: string): void {
    const held = this.held;
    if (!held || (orderId && held.id !== orderId)) return;
    clearInterval(held.timer);
    this.held = null;
    void this.claims?.release(held.id);
  }

  /** A touch, key or scan: the idle count starts over. */
  touch(): void {
    this.idle.touch();
  }

  /** Browser went online or offline. */
  setOnline(online: boolean): void {
    this.runner?.setOnline(online);
    if (online) this.stream?.nudge();
  }

  /** Send soon, for example after a payment. */
  kick(): void {
    this.runner?.kick();
  }

  /** The screen goes away, or this tab lost the lease (#132): no sync, no idle timer, no printing from here. */
  close(): void {
    this.idle.stop();
    this.releaseBill();
    this.qris?.reset();
    this.feed?.stop();
    this.stream?.stop();
    this.runner?.stop();
    this.print.stop();
  }
}

/** Open the device database and get the screen ready. Browser only (the app is a static SPA). */
export async function openCashier(): Promise<Cashier> {
  const store = await openCashierStore();
  // Replaced at build time. VITE_POS_DEMO fills the store with demo data (local demo and tests).
  // VITE_POS_PRINTER_SIM=1 only adds the simulated printer and receipt preview, with no demo data, so a
  // staging build can try the print flow on the catalog that came from the server.
  // Without either flag these branches and the demo files are not in the bundle.
  if (import.meta.env.VITE_POS_DEMO) await (await import("./demo")).seedDemo(store);
  let demoPrinter: DemoPrinter | null = null;
  if (import.meta.env.VITE_POS_DEMO || import.meta.env.VITE_POS_PRINTER_SIM === "1") {
    demoPrinter = new (await import("./print/demo-printer")).DemoPrinter();
  }
  // No real printer driver yet (native plugin, #15 follow-up): without one, jobs wait and say "Printer belum dipilih".
  // A tab that is not the active cashier prints nothing (#132), even a job that was already waiting in its run.
  const transport = (): PrintTransport | undefined => (print.stopped ? undefined : demoPrinter?.printer);
  const jobs = await IdbJobStore.open();
  const print = new PrintService({
    store: jobs,
    queue: new PrintQueue({ store: jobs, transport }),
    hasPrinter: () => transport() !== undefined,
  });
  const locks = browserLocks();
  const repo = new CashierRepository(store, locks);
  const bills = new BillRepository(store, locks);
  // The PIN is checked in a Web Worker (argon2id is slow on old tablets); the login keeps the try counts.
  const login = new PinLogin(store, createPinVerifier(), { locks });
  let cashier: Cashier | null = null;
  const engine = new CashierEngine(
    repo,
    { id: () => uuidv7(), now: () => new Date() },
    {
      onPaid: (paid) => {
        // CORE-22: the receipt carries the digital link as a QR when the business wants it.
        const token = paid.sale.receipt_token;
        void print.printSale(token ? { ...paid, receiptUrl: receiptUrl(WEB_BASE_URL, token) } : paid);
        cashier?.feed?.setPaid(paid.cart.id, paid.sale.change);
        cashier?.kick(); // the sale (and its receipt.link) is in the outbox already; send it now
      },
      onPartPaid: ({ cart, paid, before, settings, cashierName }) => {
        const slip = partReceipt(cart, paid, settings, cashierName, before);
        void print.printSlip(`part:${paid.id}`, cart.id, slip, paperOf(settings));
      },
      onDrawerChanged: () => cashier?.kick(),
      onBillOpened: (id) => cashier?.holdBill(id),
      onBillClosed: (id) => cashier?.releaseBill(id),
      claimBill: async (id) => (cashier ? cashier.claimBill(id) : null),
    },
    login,
  );
  cashier = new Cashier(engine, print, demoPrinter);
  const host = cashier;
  // What modules may reach (module-host.svelte.ts): this device's data, its session, the bill list, a nudge to sync.
  setModuleHost({
    store,
    state: () => host.state,
    syncTick: () => host.syncState,
    session: () => repo.session(),
    openBill: (id) => engine.openBill(id),
    saveExternalBill: (input) => engine.saveExternalBill(input),
    kick: () => host.kick(),
    add: (productId, variantId, qtyMilli, opts) => engine.add(productId, variantId, qtyMilli, opts),
    reprice: () => engine.reprice(),
    payWith: (method, amount) => engine.payWith(method, amount),
    printer: transport,
    discount: {
      apply: (target, input) => engine.applyModuleDiscount(target, input),
      remove: (target) => engine.removeDiscount(target),
    },
  });
  // Which modules are on comes from the pull (entity business_module); show their slots from what is already here.
  void syncRegistry(store, registry);
  await engine.init();
  const runner = await createSyncRunner(
    {
      store,
      onChanged: () => {
        void syncRegistry(store, registry);
        return engine.refreshData();
      },
      onRevoked: () => engine.deviceRevoked(),
    },
    () =>
      makeSyncTransport({
        baseUrl: API_BASE_URL,
        readToken: () => readToken(store),
        // CORE-27 rule 3: the server wants a note for a blind close; the screen asks the closer for it.
        onNoteRequired: async (requests) => {
          await repo.recordNoteRequests(requests);
          await engine.refreshNoteRequests();
        },
        // CORE-14: lost edits, lines moved to a follow-up bill, refusals of open-bill, void and refund mutations.
        onAnswers: async (answers) => {
          const list = noticesFrom(answers);
          await bills.addNotices(list);
          if (list.length > 0) await engine.refreshBills();
        },
      }),
  );
  if (runner) {
    const c = cashier;
    const live = new DeviceStream({
      baseUrl: API_BASE_URL,
      readToken: () => readToken(store),
      onEvent: (e) => c.onStreamEvent(e),
      onState: (st) => {
        c.liveState = st;
      },
    });
    cashier.qris = new QrisFlow({
      api: makeIntentApi({ baseUrl: API_BASE_URL, readToken: () => readToken(store) }),
      target: () => engine.qrisTarget(),
      id: uuidv7,
      now: Date.now,
      every: (fn, ms) => {
        const timer = setInterval(fn, ms);
        return () => clearInterval(timer);
      },
    });
    // PKG-02: the customer display mirrors the cart; the QR shows while a QRIS bill waits.
    const feed = new DisplayFeed({
      api: makeDisplayApi({ baseUrl: API_BASE_URL, readToken: () => readToken(store) }),
    });
    cashier.feed = feed;
    cashier.images = makeImageLoader({ baseUrl: API_BASE_URL, readToken: () => readToken(store) });
    feed.setCart(engine.snapshot().cart);
    cashier.qris.subscribe((v) => feed.setQris(v.step === "pending" ? v.intent.qr_payload : null));
    cashier.attachSync(runner);
    cashier.attachLive(live, makeClaimClient({ baseUrl: API_BASE_URL, readToken: () => readToken(store) }));
    // The bill restored on start asked for its hold before the claim client existed.
    const open = engine.snapshot().cart?.open ? engine.snapshot().cart?.id : undefined;
    if (open) cashier.holdBill(open);
  }
  void print.start();
  return cashier;
}

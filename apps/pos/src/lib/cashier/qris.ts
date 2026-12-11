// The cashier's side of one dynamic QRIS payment (CORE-17): ask the server for a bill, show it until it is paid,
// cancelled or expired, and hand the captured amount to the sale. No Svelte and no HTTP here: the API, the clock,
// the ticking and the ids come in through `QrisDeps`, so the flow is tested with fakes.
//
// News of the bill comes two ways: the stream event `payment_intent.status` (a signal, then read the bill), and
// `GET /payment-intents/{id}` every 3 seconds as the backup. Only the answer of the server counts: the amount that
// goes into `order.complete` is `captured_amount`, never what was asked.

import type { IntentApi, IntentFailure, PaymentIntent } from "../api/payment-intents";

export const QRIS_EVENT = "payment_intent.status";
export const QRIS_POLL_MS = 3_000;
/** After `expires_at` the server is asked; if it still says pending (clock skew), the bill counts as expired after this. */
export const QRIS_EXPIRY_GRACE_MS = 10_000;

export type QrisFailReason = "expired" | "cancelled" | "failed" | IntentFailure | "no_session";

export type QrisView =
  | { step: "idle" }
  | { step: "creating" }
  | {
      step: "pending";
      intent: PaymentIntent;
      /** Seconds of the sale window (`expires_at`). */
      secondsLeft: number;
      /** Seconds until the QR code itself dies (`qr_expires_at`, else `expires_at`). */
      qrSecondsLeft: number;
      /** The QR is dead but the sale window is still open: scanning it pays nothing new; "Perbarui QR" gets a fresh one. */
      qrExpired: boolean;
      /** The state of the last "Perbarui QR": `failed` keeps the button and says so. */
      renew: "idle" | "busy" | "failed";
    }
  | { step: "captured"; intent: PaymentIntent; amount: number }
  | { step: "failed"; reason: QrisFailReason };

export interface QrisDeps {
  api: IntentApi;
  /** The order on screen and the signed-in person, or null when there is none. */
  target: () => Promise<{ order_id: string; actor_id: string } | null>;
  /** A fresh UUIDv7. */
  id: () => string;
  /** Milliseconds since the epoch. */
  now: () => number;
  /** Calls `fn` every `ms` until the returned function is called. */
  every: (fn: () => void, ms: number) => () => void;
}

export interface QrisStart {
  method_code: string;
  /** Rupiah asked for: what is still due, or a part of it for a mixed payment. */
  amount: number;
}

/** What the sale gets once the money is in. */
export interface QrisCaptured {
  intent_id: string;
  amount: number;
}

export class QrisFlow {
  private view: QrisView = { step: "idle" };
  private readonly listeners = new Set<(v: QrisView) => void>();
  private stopTicking: (() => void) | null = null;
  private current: PaymentIntent | null = null;
  private onCaptured: ((c: QrisCaptured) => void) | null = null;
  private checking = false;
  private renewState: "idle" | "busy" | "failed" = "idle";
  private lastPoll = 0;
  /** A create that got no answer: sent again with the same id so the server never makes two bills. */
  private unsure: { key: string; id: string } | null = null;

  constructor(private readonly d: QrisDeps) {}

  get state(): QrisView {
    return this.view;
  }

  subscribe(fn: (v: QrisView) => void): () => void {
    this.listeners.add(fn);
    fn(this.view);
    return () => this.listeners.delete(fn);
  }

  /** True while a bill is being made or waits for the customer. */
  get active(): boolean {
    return this.view.step === "creating" || this.view.step === "pending";
  }

  private set(v: QrisView): void {
    this.view = v;
    for (const fn of [...this.listeners]) fn(v);
  }

  /** Asks the server for a bill and starts waiting. `onCaptured` runs once, when the money is in. */
  async start(input: QrisStart, onCaptured: (c: QrisCaptured) => void): Promise<void> {
    if (this.active) return;
    if (!Number.isSafeInteger(input.amount) || input.amount <= 0)
      return this.set({ step: "failed", reason: "failed" });
    this.set({ step: "creating" });
    const target = await this.d.target();
    if (!target) return this.set({ step: "failed", reason: "no_session" });
    const key = `${target.order_id}:${input.method_code}:${input.amount}`;
    const id = this.unsure?.key === key ? this.unsure.id : this.d.id();
    this.unsure = { key, id };
    const res = await this.d.api.create({
      id,
      order_id: target.order_id,
      method_code: input.method_code,
      amount: input.amount,
      actor_id: target.actor_id,
    });
    if (this.view.step !== "creating") return; // cancelled or disposed while waiting
    if (!res.ok) {
      if (res.reason !== "offline" && res.reason !== "failed") this.unsure = null;
      return this.set({ step: "failed", reason: res.reason });
    }
    this.unsure = null;
    this.onCaptured = onCaptured;
    this.current = res.intent;
    this.renewState = "idle";
    if (res.intent.status !== "pending") return this.settle(res.intent);
    this.lastPoll = this.d.now();
    this.show(res.intent);
    this.stopTicking = this.d.every(() => this.tick(), 1_000);
  }

  /** The stream said something about a bill: read it if it is ours. */
  onStreamEvent(e: { event: string; data: unknown }): void {
    if (e.event !== QRIS_EVENT || !this.current || this.view.step !== "pending") return;
    const d = e.data as { intent_id?: unknown } | null;
    if (d && d.intent_id === this.current.id) void this.refresh();
  }

  /**
   * "Perbarui QR": a fresh code for the same bill (`POST .../renew-qr`), shown after the QR died but the sale window is
   * still open. Waiting goes on meanwhile: a payment made with the old code still counts. No answer keeps the button.
   */
  async renew(): Promise<void> {
    const intent = this.current;
    if (!intent || this.view.step !== "pending" || this.renewState === "busy") return;
    this.renewState = "busy";
    this.show(intent);
    const res = await this.d.api.renew(intent.id);
    if (this.current !== intent || this.view.step !== "pending") return;
    if (!res.ok) {
      this.renewState = "failed";
      this.show(intent);
      if (res.reason === "refused" || res.reason === "not_found") void this.refresh();
      return;
    }
    this.renewState = "idle";
    if (res.intent.status !== "pending") return this.settle(res.intent);
    this.current = res.intent;
    this.lastPoll = this.d.now();
    this.show(res.intent);
  }

  /** "Batal": the bill is cancelled on the server. If it was paid in the meantime, the payment is kept. */
  async cancel(): Promise<void> {
    const intent = this.current;
    if (!intent || this.view.step !== "pending") {
      this.reset();
      return;
    }
    this.halt();
    const res = await this.d.api.cancel(intent.id);
    if (res.ok && res.intent.status === "captured") return this.settle(res.intent);
    this.reset(false);
  }

  /** Back to the start (after a failure, or when the screen closes). A bill still waiting is cancelled. */
  reset(cancelOnServer = true): void {
    const intent = this.current;
    const waiting = cancelOnServer && this.view.step === "pending";
    this.halt();
    this.current = null;
    this.renewState = "idle";
    this.onCaptured = null;
    if (waiting && intent) void this.d.api.cancel(intent.id);
    this.set({ step: "idle" });
  }

  private halt(): void {
    this.stopTicking?.();
    this.stopTicking = null;
  }

  private show(intent: PaymentIntent): void {
    const now = this.d.now();
    const left = Math.max(Math.ceil((Date.parse(intent.expires_at) - now) / 1_000), 0);
    const qr = intent.qr_expires_at ? Date.parse(intent.qr_expires_at) : Number.NaN;
    const qrLeft = Number.isNaN(qr) ? left : Math.min(Math.max(Math.ceil((qr - now) / 1_000), 0), left);
    this.set({
      step: "pending",
      intent,
      secondsLeft: left,
      qrSecondsLeft: qrLeft,
      qrExpired: qrLeft <= 0 && left > 0,
      renew: this.renewState,
    });
  }

  private tick(): void {
    const intent = this.current;
    if (!intent || this.view.step !== "pending") return;
    this.show(intent);
    const now = this.d.now();
    if (now - this.lastPoll >= QRIS_POLL_MS) void this.refresh();
  }

  private async refresh(): Promise<void> {
    const intent = this.current;
    if (!intent || this.checking || this.view.step !== "pending") return;
    this.checking = true;
    this.lastPoll = this.d.now();
    try {
      const res = await this.d.api.get(intent.id);
      if (this.current !== intent || this.view.step !== "pending") return;
      if (!res.ok) return; // no answer: keep waiting, the next poll or event tries again
      if (res.intent.status !== "pending") return this.settle(res.intent);
      if (this.d.now() > Date.parse(intent.expires_at) + QRIS_EXPIRY_GRACE_MS) {
        this.halt();
        this.set({ step: "failed", reason: "expired" });
      }
    } finally {
      this.checking = false;
    }
  }

  private settle(intent: PaymentIntent): void {
    this.halt();
    if (intent.status === "captured") {
      // The server's amount, not the one asked for. A capture without an amount cannot be put on a sale.
      if (intent.captured_amount === null || intent.captured_amount <= 0) {
        this.set({ step: "failed", reason: "failed" });
        return;
      }
      const amount = intent.captured_amount;
      const done = this.onCaptured;
      this.onCaptured = null;
      this.set({ step: "captured", intent, amount });
      done?.({ intent_id: intent.id, amount });
      return;
    }
    this.set({ step: "failed", reason: intent.status === "pending" ? "failed" : intent.status });
  }

  /** The screen is gone: stop the timers; a bill still waiting is cancelled. */
  dispose(): void {
    this.reset();
    this.listeners.clear();
  }
}

/** `secondsLeft` as m:ss for the countdown ("14:59"). */
export function countdownText(seconds: number): string {
  const s = Math.max(Math.floor(seconds), 0);
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
}

// The cashier's side of the customer display (PKG-02): watches the cart, the QRIS bill and the payment, and publishes
// what the customer should see through `PUT /v1/display/state`. It runs beside the sale and never holds it up: a failed
// publish is forgotten, and a cashier with no customer display paired stops publishing (the server says how many
// displays there are) and only asks again once a minute, or when a display says hello. No Svelte, no HTTP here: the
// API and the timers come in, so it is tested with fakes.

import type { DisplayApi, DisplayState } from "../api/display";
import type { Cart } from "../cashier/types";
import { buildDisplayState, type Context, IDLE, KEEPALIVE_MS, sameState, THANKS_MS } from "./display-state";

/** A publish with no answer is tried again after this (times the try number), at most this many times. */
const RETRY_MS = 2_000;
const MAX_RETRIES = 3;

export interface FeedDeps {
  api: DisplayApi;
  /** Milliseconds between two looks at a cashier with no display. Default one minute. */
  probeMs?: number;
  /** Quiet time before a change is sent, so typing a quantity is one publish. Default 150 ms. */
  debounceMs?: number;
  now?: () => number;
  after?: (fn: () => void, ms: number) => () => void;
}

export class DisplayFeed {
  private cart: Cart | null = null;
  private qris: string | null = null;
  private paid: { cartId: string; change: number; until: number } | null = null;
  private last: DisplayState | null = null;
  private displays = 1; // assume one until the server says otherwise
  private nextProbe = 0;
  private stopped = false;
  private cancel: (() => void) | null = null;
  private inflight = false;
  private retries = 0;
  private keep: (() => void) | null = null;
  private again = false;
  private readonly after: (fn: () => void, ms: number) => () => void;
  private readonly now: () => number;

  constructor(private readonly d: FeedDeps) {
    this.now = d.now ?? Date.now;
    this.after =
      d.after ??
      ((fn, ms) => {
        const t = setTimeout(fn, ms);
        return () => clearTimeout(t);
      });
  }

  /** The cart on screen changed (null: none). A new cart with lines ends "Terima kasih". */
  setCart(cart: Cart | null): void {
    this.cart = cart;
    if (this.paid && cart && cart.id !== this.paid.cartId) this.paid = null;
    this.schedule();
  }

  /** The QR of the QRIS bill the customer should scan, or null when none is shown. */
  setQris(qr: string | null): void {
    this.qris = qr;
    this.schedule();
  }

  /** The sale was paid: show "Terima kasih" (with the change) and let it go after a while. */
  setPaid(cartId: string, change: number): void {
    this.paid = { cartId, change, until: this.now() + THANKS_MS };
    this.qris = null;
    this.schedule();
    // Back to the welcome screen on its own, whatever the display does with its own timer.
    this.after(() => {
      if (this.paid && this.now() >= this.paid.until) {
        this.paid = null;
        this.schedule();
      }
    }, THANKS_MS + 50);
  }

  /** A customer display started and asked: publish again, even when nothing changed. */
  republish(): void {
    this.displays = 1;
    this.last = null;
    this.schedule();
  }

  stop(): void {
    this.stopped = true;
    this.keep?.();
    this.cancel?.();
    this.cancel = null;
  }

  /** What would be published now. */
  current(): DisplayState {
    const ctx: Context = { qris: this.qris, paid: this.paid ? { change: this.paid.change } : null };
    return buildDisplayState(this.cart, ctx);
  }

  private schedule(): void {
    if (this.stopped) return;
    this.cancel?.();
    this.cancel = this.after(() => void this.flush(), this.d.debounceMs ?? 150);
  }

  private async flush(): Promise<void> {
    this.cancel = null;
    if (this.stopped) return;
    if (this.inflight) {
      this.again = true;
      return;
    }
    const state = this.current();
    // No display paired: look again once a minute instead of publishing every key press.
    if (this.displays === 0 && this.now() < this.nextProbe) return;
    if (sameState(this.last, state) && this.displays > 0) return;
    this.inflight = true;
    try {
      const n = await this.d.api.publish(state);
      if (n !== null) {
        this.displays = n;
        this.last = n > 0 ? state : null;
        this.nextProbe = this.now() + (this.d.probeMs ?? 60_000);
        this.retries = 0;
        // A cart or QR on screen is published again every minute, so the display's own staleness limit (3 minutes)
        // never blanks a live one; the welcome screen needs nothing.
        this.keep?.();
        this.keep = null;
        if (n > 0 && state.phase !== "idle") {
          this.keep = this.after(() => {
            this.last = null;
            this.schedule();
          }, KEEPALIVE_MS);
        }
      } else if (this.retries < MAX_RETRIES) {
        // No answer (offline, a refused burst, a slow server): the display must not keep an old cart or QR, so the
        // latest state is tried again soon, three times, then left to the next change or keepalive.
        this.retries++;
        this.last = null;
        this.after(() => this.schedule(), RETRY_MS * this.retries);
      }
    } finally {
      this.inflight = false;
      if (this.again) {
        this.again = false;
        this.schedule();
      }
    }
  }
}

export { IDLE };

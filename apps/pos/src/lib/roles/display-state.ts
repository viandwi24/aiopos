// What the customer display shows (PKG-02, docs/specs/device-roles.md "Layar pelanggan"). Two halves, both pure:
//   - the cashier's half turns the cart into a `DisplayState` using the same functions the till uses (`totals`,
//     `lineTotal`), so every number on the display was computed by `computeOrder`;
//   - the display's half reads what arrives and decides what to show, including going back to the welcome screen.
// The display never adds, subtracts or rounds money: it prints the numbers it is given.

import type { DisplayState } from "../api/display";
import { activeLines, formatQty, lineTotal, totals } from "../cashier/cart";
import type { Cart } from "../cashier/types";

/** The server takes 15 lines; the rest is counted in `more`. */
export const MAX_LINES = 15;
/** The longest QR payload the server takes. */
export const MAX_QRIS = 1500;
/** "Terima kasih" stays this long, then the welcome screen comes back. */
export const THANKS_MS = 8_000;
/** The display shows the welcome screen when nothing came for this long (cashier gone or offline). */
export const STALE_MS = 3 * 60 * 1000;
/** The cashier publishes again this often while a cart or QR is on (a keepalive), so the shorter limit never blanks a live one. */
export const KEEPALIVE_MS = 60_000;
/** A display follows the cashier it started with until that one goes quiet this long or is idle (two tills, one display). */
export const FOLLOW_MS = 20_000;

export const IDLE: DisplayState = { phase: "idle" };

export interface Context {
  /** The QR of the dynamic QRIS bill the customer is to scan, while one is shown. */
  qris?: string | null;
  /** A sale was just paid: the change handed back (cash only; 0 when none). */
  paid?: { change: number } | null;
}

/** The state the cashier publishes for this cart. Never throws: a cart that cannot be priced is the welcome screen. */
export function buildDisplayState(cart: Cart | null, ctx: Context = {}): DisplayState {
  if (ctx.paid) return { phase: "thanks", change: Math.max(0, ctx.paid.change) };
  if (!cart) return IDLE;
  const lines = activeLines(cart);
  if (lines.length === 0) return IDLE;
  try {
    const t = totals(cart);
    const shown = lines.slice(0, MAX_LINES).map((l) => ({
      name: l.variant_name ? `${l.product_name} · ${l.variant_name}` : l.product_name,
      qty: formatQty(l.qty_milli),
      total: lineTotal(l),
    }));
    const base = {
      lines: shown,
      more: lines.length - shown.length,
      subtotal: t.subtotal,
      discount: t.order_discount,
      // Service charge, tax and rounding together: the one number that closes the sum without the display adding.
      extra: t.total - (t.subtotal - t.order_discount),
      total: t.total,
    };
    const qr = ctx.qris && ctx.qris.length <= MAX_QRIS ? ctx.qris : null;
    return qr ? { phase: "qris", ...base, qris: qr } : { phase: "cart", ...base, qris: null };
  } catch {
    return IDLE;
  }
}

/** True when two states are the same to the customer, so the cashier does not publish twice. */
export function sameState(a: DisplayState | null, b: DisplayState): boolean {
  return a !== null && JSON.stringify(a) === JSON.stringify(b);
}

const isInt = (v: unknown): v is number => typeof v === "number" && Number.isSafeInteger(v);

/** A `display.state` event's data as a state, or null when it is not one (a bad event never blanks the screen). */
export function readState(data: unknown): DisplayState | null {
  if (!data || typeof data !== "object") return null;
  const o = data as Record<string, unknown>;
  const phase = o.phase;
  if (phase !== "idle" && phase !== "cart" && phase !== "qris" && phase !== "thanks") return null;
  const lines = Array.isArray(o.lines)
    ? o.lines.flatMap((l) => {
        if (!l || typeof l !== "object") return [];
        const x = l as Record<string, unknown>;
        return typeof x.name === "string" && typeof x.qty === "string" && isInt(x.total)
          ? [{ name: x.name, qty: x.qty, total: x.total }]
          : [];
      })
    : [];
  const money = (k: string): number => (isInt(o[k]) ? (o[k] as number) : 0);
  return {
    phase,
    lines,
    more: isInt(o.more) ? o.more : 0,
    subtotal: money("subtotal"),
    discount: money("discount"),
    extra: money("extra"),
    total: money("total"),
    qris: typeof o.qris === "string" && o.qris !== "" ? o.qris : null,
    change: money("change"),
  };
}

/** Which cashier device published an event (the signal carries `cashier_device_id`), or null. */
export function readFrom(data: unknown): string | null {
  const id = (data as { cashier_device_id?: unknown } | null)?.cashier_device_id;
  return typeof id === "string" && id !== "" ? id : null;
}

/** What the screen is showing: the state, when it arrived (device clock, ms) and the cashier it came from. */
export interface View {
  state: DisplayState;
  at: number;
  from: string | null;
}

export const START: View = { state: IDLE, at: 0, from: null };

/**
 * A new state arrived from cashier `from`. With two tills the display stays with the one it is showing (never a
 * flip between two customers' carts) until that one is idle or has been quiet for FOLLOW_MS.
 */
export function received(prev: View, state: DisplayState, now: number, from: string | null = null): View {
  const busy = prev.state.phase !== "idle" && now - prev.at < FOLLOW_MS;
  if (busy && prev.from && from && prev.from !== from) return prev;
  return { state, at: now, from };
}

/** The clock moved: "Terima kasih" ends, and a screen nobody has fed for long goes back to the welcome screen. */
export function tick(v: View, now: number): View {
  if (v.state.phase === "idle") return v;
  const limit = v.state.phase === "thanks" ? THANKS_MS : STALE_MS;
  return now - v.at >= limit ? { state: IDLE, at: now, from: null } : v;
}

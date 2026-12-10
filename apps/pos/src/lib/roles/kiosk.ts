// The kiosk's order (PKG-02, docs/specs/device-roles.md "Kios"). Pure: the cart of one customer, the label shown to
// them, the `kiosk.order.submit` mutation, and the idle rule. The kiosk sends NO price: the server reads the catalog
// and prices the order, so the totals on screen are a courtesy from `computeOrder` and never what is charged.

import { computeOrder } from "@pos/contracts";
import type { NewMutation } from "@pos/sync";

export const MAX_QTY = 20;
export const MAX_LINES = 30;
/** The kiosk goes back to the welcome screen after this long without a touch (a customer who walked away). */
export const IDLE_MS = 20_000;
/** After sending, "Pesanan terkirim" shows this long. */
export const DONE_MS = 8_000;

export interface KioskLine {
  /** Local key of the line (a variant with other options is another line). */
  key: string;
  product_id: string;
  variant_id: string;
  name: string;
  variant_name: string;
  unit_price: number;
  modifier_ids: string[];
  /** Sum of the chosen options' price deltas (for the on-screen total only). */
  modifiers_total: number;
  modifier_names: string[];
  qty: number;
  note: string;
}

export interface KioskCart {
  lines: KioskLine[];
}

export const EMPTY_CART: KioskCart = { lines: [] };

const keyOf = (variantId: string, modifierIds: ReadonlyArray<string>, note: string): string =>
  `${variantId}|${[...modifierIds].sort().join(",")}|${note.trim()}`;

export interface AddInput {
  product_id: string;
  variant_id: string;
  name: string;
  variant_name: string;
  unit_price: number;
  modifier_ids?: string[];
  modifiers_total?: number;
  modifier_names?: string[];
  note?: string;
}

/** One more of a variant. The same variant with the same options and note is the same line. Capped at 20 and 30 lines. */
export function add(cart: KioskCart, input: AddInput): KioskCart {
  const modifier_ids = input.modifier_ids ?? [];
  const note = (input.note ?? "").trim().slice(0, 100);
  const key = keyOf(input.variant_id, modifier_ids, note);
  const i = cart.lines.findIndex((l) => l.key === key);
  if (i >= 0) {
    const l = cart.lines[i] as KioskLine;
    return { lines: cart.lines.map((x, j) => (j === i ? { ...l, qty: Math.min(l.qty + 1, MAX_QTY) } : x)) };
  }
  if (cart.lines.length >= MAX_LINES) return cart;
  return {
    lines: [
      ...cart.lines,
      {
        key,
        product_id: input.product_id,
        variant_id: input.variant_id,
        name: input.name,
        variant_name: input.variant_name,
        unit_price: input.unit_price,
        modifier_ids: [...modifier_ids],
        modifiers_total: input.modifiers_total ?? 0,
        modifier_names: input.modifier_names ?? [],
        qty: 1,
        note,
      },
    ],
  };
}

/** Change a line's quantity by `delta`; reaching 0 removes it. */
export function change(cart: KioskCart, key: string, delta: number): KioskCart {
  return {
    lines: cart.lines.flatMap((l) => {
      if (l.key !== key) return [l];
      const qty = Math.min(l.qty + delta, MAX_QTY);
      return qty <= 0 ? [] : [{ ...l, qty }];
    }),
  };
}

export function remove(cart: KioskCart, key: string): KioskCart {
  return { lines: cart.lines.filter((l) => l.key !== key) };
}

export const count = (cart: KioskCart): number => cart.lines.reduce((n, l) => n + l.qty, 0);

/** The sum shown on the kiosk: items only, from `computeOrder`. Tax and service are added at the counter. */
export function subtotal(cart: KioskCart): number {
  return computeOrder({
    lines: cart.lines.map((l) => ({
      unit_price: l.unit_price,
      modifiers_total: l.modifiers_total,
      qty_milli: l.qty * 1000,
      tax_exempt: false,
    })),
  }).subtotal;
}

/** "K3-005": the device code and the count of orders this device sent today (the server keeps no counter for it). */
export function orderLabel(deviceCode: string, sentToday: number): string {
  return `${deviceCode}-${String(sentToday + 1).padStart(3, "0")}`.slice(0, 20);
}

/** The local day, `YYYY-MM-DD` (the label's counter restarts each day). */
export function dayOf(now: Date): string {
  const p = (n: number) => String(n).padStart(2, "0");
  return `${now.getFullYear()}-${p(now.getMonth() + 1)}-${p(now.getDate())}`;
}

/** The per-day counter kept in local meta: `{ day, n }`. */
export interface Counter {
  day: string;
  n: number;
}

/** The counter for today and the label it gives to the next order; the new counter is stored with the order. */
export function nextLabel(
  prev: Counter | null,
  deviceCode: string,
  now: Date,
): { label: string; counter: Counter } {
  const day = dayOf(now);
  const sent = prev && prev.day === day ? prev.n : 0;
  return { label: orderLabel(deviceCode, sent), counter: { day, n: sent + 1 } };
}

/** `kiosk.order.submit`. `actor_id` is the device id (a kiosk has no signed-in person). `id` is a UUIDv7. */
export function submitMutation(cart: KioskCart, id: string, label: string, deviceId: string): NewMutation {
  return {
    type: "kiosk.order.submit",
    actor_id: deviceId,
    payload: {
      id,
      label,
      lines: cart.lines.map((l) => ({
        variant_id: l.variant_id,
        qty: l.qty,
        ...(l.modifier_ids.length > 0 ? { modifier_ids: l.modifier_ids } : {}),
        ...(l.note ? { note: l.note } : {}),
      })),
    },
  };
}

/** True when the kiosk should go back to the welcome screen: a cart (or the done screen) nobody touched. */
export function expired(lastTouch: number, now: number, ms: number = IDLE_MS): boolean {
  return now - lastTouch >= ms;
}

/** The module whose inbox receives the kiosk's orders. */
export const MODULE_KEY = "fnb.qr_order";

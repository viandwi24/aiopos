// Rules of the cashier side of sales.online_orders, pure and testable: which price a channel gives a variant, how a
// cart's channel is kept, the mutations a sale or a saved bill sends, and whether an incoming order can be accepted.
// Money is never added up here: a channel price is only the number that becomes a line's `unit_price`.
import type { PaymentMethod } from "../../cashier/types";
import type { ChannelRow, InboundRow } from "./rows";

/** The channel of a cart that is not paid yet, kept on the device by cart id. */
export interface CartChannel {
  channel_id: string;
  external_ref: string | null;
  /** Set when the cart was made from an incoming order: the decision goes with the sale or the saved bill. */
  inbound_id: string | null;
  /** The provider's own unit price per variant for an incoming order; takes precedence over the channel's list. */
  prices?: Record<string, number>;
  /** True once `online.orders.tag` was queued for the saved bill (a later change sends it again). */
  sent?: boolean;
}

export type Drafts = Record<string, CartChannel>;

/** Old drafts beyond this many are forgotten (carts never finished). */
export const KEEP_DRAFTS = 60;
export const MAX_REF = 100;

/** The drafts with `cartId` set to `value` (null forgets it). Insertion order decides what is dropped first. */
export function withDraft(drafts: Drafts, cartId: string, value: CartChannel | null): Drafts {
  const next: Drafts = {};
  for (const [k, v] of Object.entries(drafts)) if (k !== cartId) next[k] = v;
  if (value) next[cartId] = value;
  const keys = Object.keys(next);
  for (const k of keys.slice(0, Math.max(0, keys.length - KEEP_DRAFTS))) delete next[k];
  return next;
}

/** A draft read from storage; entries that are not shaped right are dropped. */
export function readDrafts(raw: unknown): Drafts {
  if (typeof raw !== "object" || raw === null || Array.isArray(raw)) return {};
  const out: Drafts = {};
  for (const [cart, v] of Object.entries(raw)) {
    if (typeof v !== "object" || v === null) continue;
    const d = v as Record<string, unknown>;
    if (typeof d.channel_id !== "string" || d.channel_id === "") continue;
    const prices: Record<string, number> = {};
    if (typeof d.prices === "object" && d.prices !== null) {
      for (const [variant, p] of Object.entries(d.prices))
        if (Number.isSafeInteger(p) && (p as number) >= 0) prices[variant] = p as number;
    }
    out[cart] = {
      channel_id: d.channel_id,
      external_ref: typeof d.external_ref === "string" && d.external_ref !== "" ? d.external_ref : null,
      inbound_id: typeof d.inbound_id === "string" && d.inbound_id !== "" ? d.inbound_id : null,
      ...(Object.keys(prices).length > 0 ? { prices } : {}),
      ...(d.sent === true ? { sent: true } : {}),
    };
  }
  return out;
}

/** Channels the cashier can choose, in the owner's order. */
export function activeChannels(rows: ReadonlyArray<ChannelRow>): ChannelRow[] {
  return rows
    .filter((c) => !c.archived_at)
    .sort((a, b) => a.sort - b.sort || a.name.localeCompare(b.name, "id") || a.id.localeCompare(b.id));
}

/** The price the cart pays for a variant: the incoming order's own, else the channel's list, else null (catalog). */
export function channelPriceOf(
  draft: CartChannel | undefined,
  channel: ChannelRow | undefined,
  variantId: string,
): number | null {
  if (!draft) return null;
  const own = draft.prices?.[variantId];
  if (own !== undefined) return own;
  const listed = channel?.prices[variantId];
  return listed !== undefined ? listed : null;
}

/** The text typed as the order number at the provider, cut to what the server takes; null when empty. */
export function cleanRef(input: string): string | null {
  const t = input.trim().slice(0, MAX_REF);
  return t === "" ? null : t;
}

/** One mutation to queue; the repository adds the actor and the ids. */
export interface Queued {
  type: "online.orders.tag" | "online.orders.decide";
  payload: Record<string, unknown>;
}

/** What a cart that belongs to a channel sends once the order exists on the server (after save_open or complete). */
export function mutationsFor(orderId: string, d: CartChannel): Queued[] {
  const out: Queued[] = [
    {
      type: "online.orders.tag",
      payload: { order_id: orderId, channel_id: d.channel_id, external_ref: d.external_ref },
    },
  ];
  if (d.inbound_id) {
    out.push({
      type: "online.orders.decide",
      payload: { inbound_id: d.inbound_id, decision: "accepted", order_id: orderId },
    });
  }
  return out;
}

export function rejectMutation(inboundId: string): Queued {
  return { type: "online.orders.decide", payload: { inbound_id: inboundId, decision: "rejected" } };
}

export type AcceptCheck =
  | { ok: true }
  | { ok: false; reason: "unknown_item" | "ambiguous_price" | "cart_busy" };

/** Whether an incoming order can fill the cart now: every line known to this device's catalog and the cart empty. */
export function checkAccept(
  inbound: InboundRow,
  knownVariants: ReadonlySet<string>,
  cartLines: number,
): AcceptCheck {
  if (inbound.lines.some((l) => !l.variant_id || !knownVariants.has(l.variant_id)))
    return { ok: false, reason: "unknown_item" };
  if (conflictingPrices(inbound)) return { ok: false, reason: "ambiguous_price" };
  if (cartLines > 0) return { ok: false, reason: "cart_busy" };
  return { ok: true };
}

/**
 * True when one variant appears on two lines with different unit prices. The cart prices a variant once, so such an
 * order cannot be rebuilt faithfully (the total would differ from the provider's); the cashier rejects it instead of
 * guessing. The same price on two lines is fine.
 */
export function conflictingPrices(inbound: InboundRow): boolean {
  const seen = new Map<string, number>();
  for (const l of inbound.lines) {
    if (!l.variant_id) continue;
    const prev = seen.get(l.variant_id);
    if (prev !== undefined && prev !== l.unit_price) return true;
    seen.set(l.variant_id, l.unit_price);
  }
  return false;
}

/** The unit price per variant of an incoming order (the provider's price), for the cart's draft. Check `conflictingPrices` first. */
export function inboundPrices(inbound: InboundRow): Record<string, number> {
  const out: Record<string, number> = {};
  for (const l of inbound.lines) if (l.variant_id) out[l.variant_id] = l.unit_price;
  return out;
}

/** The channel's own settlement method when this till has it and it is not cash or kasbon; else null. */
export function settlementMethod(
  channel: ChannelRow | undefined,
  methods: ReadonlyArray<PaymentMethod>,
): PaymentMethod | null {
  if (!channel?.payment_method_code) return null;
  const m = methods.find((x) => x.code === channel.payment_method_code);
  return m && m.kind === "manual" ? m : null;
}

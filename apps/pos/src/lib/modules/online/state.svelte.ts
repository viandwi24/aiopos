// The one shared state of the online-orders module on the cashier: channels and incoming orders pulled from the
// server, and the channel chosen for each cart. Everything is read from the local store and written to the outbox
// (apps/pos/AGENTS.md: the cashier never calls fetch). The price hook and the sale hook read the plain `cache`
// below because the core asks them synchronously.

import { getModuleHost, type ModuleHost, onBillSaved } from "../../cashier/module-host.svelte";
import { registerPriceHook } from "../../cashier/price-hooks";
import { registerSaleHook } from "../../cashier/sale-hooks";
import type { Cart } from "../../cashier/types";
import {
  activeChannels,
  type CartChannel,
  channelPriceOf,
  checkAccept,
  cleanRef,
  type Drafts,
  inboundPrices,
  mutationsFor,
  type Queued,
  readDrafts,
  rejectMutation,
  withDraft,
} from "./logic";
import { CHANNELS_TABLE, type ChannelRow, INBOUND_TABLE, type InboundRow } from "./rows";

const DRAFT_KEY = "sales.online_orders.drafts";

/** What the synchronous hooks read; the reactive copies below are for the screen. */
const cache: { drafts: Drafts; channels: ChannelRow[] } = { drafts: {}, channels: [] };

registerPriceHook((cartId, variantId) => {
  const draft = cache.drafts[cartId];
  return channelPriceOf(
    draft,
    cache.channels.find((c) => c.id === draft?.channel_id),
    variantId,
  );
});

registerSaleHook((cart) => {
  const draft = cache.drafts[cart.id];
  return draft ? mutationsFor(cart.id, draft) : [];
});

class OnlineUi {
  channels = $state.raw<ChannelRow[]>([]);
  inbound = $state.raw<InboundRow[]>([]);
  drafts = $state.raw<Drafts>({});
  open = $state(false);
  #unsubscribe: (() => void) | null = null;

  /** Read the device's copy again: channels, waiting orders, the carts' channels. */
  async reload(host: ModuleHost): Promise<void> {
    const [channels, inbound, raw] = await Promise.all([
      host.store.list<ChannelRow>(CHANNELS_TABLE),
      host.store.list<InboundRow>(INBOUND_TABLE),
      host.store.getMeta<unknown>(DRAFT_KEY),
    ]);
    this.channels = activeChannels(channels);
    this.inbound = inbound
      .filter((i) => !i.archived_at)
      .sort((a, b) => a.received_at.localeCompare(b.received_at));
    this.#setDrafts(readDrafts(raw));
    cache.channels = this.channels;
    this.#listen();
  }

  #setDrafts(next: Drafts): void {
    this.drafts = next;
    cache.drafts = next;
  }

  /** Once per page: a saved bill sends the channel of its cart behind `order.save_open`. */
  #listen(): void {
    // The listener resolves the host when it fires, not when it was registered: training mode swaps the host, and a
    // bill saved there must not send its tag through the real one (or the other way round).
    this.#unsubscribe ??= onBillSaved((id) => {
      const current = getModuleHost();
      return current ? this.saved(current, id) : undefined;
    });
  }

  draftOf(cart: Cart | null): CartChannel | undefined {
    return cart ? this.drafts[cart.id] : undefined;
  }

  channelOf(cart: Cart | null): ChannelRow | undefined {
    const d = this.draftOf(cart);
    return d ? this.channels.find((c) => c.id === d.channel_id) : undefined;
  }

  async #persist(host: ModuleHost, next: Drafts): Promise<void> {
    this.#setDrafts(next);
    await host.store.setMeta(DRAFT_KEY, next);
  }

  /**
   * Choose the channel of the cart on screen (null: none). The cart's unsaved lines take the channel's prices at once;
   * an open bill also sends the change, since its first send happened when it was saved.
   */
  async choose(host: ModuleHost, cart: Cart, channelId: string | null, ref: string): Promise<boolean> {
    try {
      const prev = this.drafts[cart.id];
      const value: CartChannel | null = channelId
        ? {
            channel_id: channelId,
            external_ref: cleanRef(ref),
            inbound_id: prev?.inbound_id ?? null,
            ...(prev?.prices ? { prices: prev.prices } : {}),
          }
        : null;
      if (value && cart.open) {
        const session = await host.session();
        if (!session) return false;
        const sent: CartChannel = { ...value, sent: true };
        await this.#persist(host, withDraft(this.drafts, cart.id, sent));
        await host.store.write({
          mutations: mutationsFor(cart.id, sent)
            .filter((m) => m.type === "online.orders.tag")
            .map((m) => queue(m, session.membership_id)),
        });
        host.kick();
      } else {
        await this.#persist(host, withDraft(this.drafts, cart.id, value));
      }
      host.reprice?.();
      return true;
    } catch {
      return false;
    }
  }

  /** The cart was saved as an open bill: send its channel (and the decision on an incoming order) behind `order.save_open`. */
  async saved(host: ModuleHost, cartId: string): Promise<void> {
    const d = this.drafts[cartId] ?? cache.drafts[cartId];
    if (!d || d.sent) return;
    const session = await host.session();
    if (!session) return;
    await host.store.write({
      mutations: mutationsFor(cartId, d).map((m) => queue(m, session.membership_id)),
    });
    await this.#persist(host, withDraft(this.drafts, cartId, { ...d, sent: true }));
    host.kick();
  }

  /** Fill the empty cart on screen with an incoming order: its channel, the provider's prices and its items. */
  async accept(
    host: ModuleHost,
    inbound: InboundRow,
  ): Promise<"ok" | "unknown_item" | "ambiguous_price" | "cart_busy" | "failed"> {
    const state = host.state();
    const cart = state.cart;
    if (!cart || !host.add) return "failed";
    const known = new Set(state.catalog.products.flatMap((p) => p.variants.map((v) => v.id)));
    const lines = cart.lines.filter((l) => l.status === "active").length;
    const check = checkAccept(inbound, known, lines);
    if (!check.ok) return check.reason;
    // The draft goes first and synchronously: the price hook is asked while the items are added.
    this.#setDrafts(
      withDraft(this.drafts, cart.id, {
        channel_id: inbound.channel_id,
        external_ref: inbound.external_ref,
        inbound_id: inbound.id,
        prices: inboundPrices(inbound),
      }),
    );
    for (const line of inbound.lines) {
      const product = state.catalog.products.find((p) => p.variants.some((v) => v.id === line.variant_id));
      if (product && line.variant_id) host.add(product.id, line.variant_id, line.qty_milli);
    }
    try {
      await host.store.setMeta(DRAFT_KEY, this.drafts);
    } catch {
      return "failed";
    }
    return "ok";
  }

  async reject(host: ModuleHost, inbound: InboundRow): Promise<boolean> {
    try {
      const session = await host.session();
      if (!session) return false;
      await host.store.write({ mutations: [queue(rejectMutation(inbound.id), session.membership_id)] });
      host.kick();
      // Gone from this till at once; the server's archive confirms it on the next pull.
      this.inbound = this.inbound.filter((i) => i.id !== inbound.id);
      return true;
    } catch {
      return false;
    }
  }
}

function queue(m: Queued, actorId: string) {
  return { type: m.type, actor_id: actorId, payload: m.payload };
}

export const onlineUi = new OnlineUi();

import { describe, expect, test } from "bun:test";
import { addItem, repriceLines, totals } from "../../cashier/cart";
import { emptyCart, product } from "../../cashier/fixtures";
import { hookedPrice, registerPriceHook } from "../../cashier/price-hooks";
import type { PaymentMethod } from "../../cashier/types";
import {
  activeChannels,
  channelPriceOf,
  checkAccept,
  cleanRef,
  conflictingPrices,
  inboundPrices,
  KEEP_DRAFTS,
  mutationsFor,
  readDrafts,
  rejectMutation,
  settlementMethod,
  withDraft,
} from "./logic";
import { applyOnlineChange, type ChannelRow, type InboundRow, readChannel, readInbound } from "./rows";

const ch = (id: string, name: string, extra: Partial<ChannelRow> = {}): ChannelRow => ({
  id,
  name,
  payment_method_code: null,
  sort: 0,
  prices: {},
  archived_at: null,
  ...extra,
});
const inbound = (extra: Partial<InboundRow> = {}): InboundRow => ({
  id: "in1",
  channel_id: "c1",
  external_ref: "F-1",
  customer_name: null,
  note: null,
  lines: [{ name: "Kopi", sku: "SKU-1", variant_id: "v1", qty_milli: 2000, unit_price: 25_000 }],
  total: 50_000,
  received_at: "2026-12-09T01:00:00Z",
  archived_at: null,
  ...extra,
});

describe("readChannel / readInbound", () => {
  test("reads a channel with its price list and drops prices that are not whole rupiah", () => {
    const r = readChannel("c1", {
      name: "GoFood",
      payment_method_code: "saldo_gofood",
      sort: 2,
      prices: { v1: 30000, v2: 1.5, v3: -1 },
    });
    expect(r?.prices).toEqual({ v1: 30000 });
    expect(r?.payment_method_code).toBe("saldo_gofood");
    expect(readChannel("c1", { name: "" })).toBeNull();
  });

  test("an incoming order with a line that cannot be read is not shown at all", () => {
    expect(
      readInbound("i", { channel_id: "c", total: 1, lines: [{ name: "x", qty_milli: 0, unit_price: 1 }] }),
    ).toBeNull();
    expect(
      readInbound("i", { channel_id: "c", total: 1, lines: [{ name: "x", qty_milli: 1000, unit_price: 1 }] })
        ?.lines,
    ).toHaveLength(1);
  });

  test("an archive keeps the old row and marks it", async () => {
    const written: Record<string, unknown>[] = [];
    const store = { get: async () => ({ id: "c1", name: "GoFood" }) } as never;
    const r = await applyOnlineChange(
      store,
      { entity: "online_channel", op: "archive" } as never,
      "c1",
      null,
      "T",
      (_t, row) => written.push(row),
    );
    expect(r).toBe("ok");
    expect(written[0]).toMatchObject({ id: "c1", name: "GoFood", archived_at: "T" });
    expect(
      await applyOnlineChange(store, { entity: "order", op: "upsert" } as never, "x", {}, "T", () => {}),
    ).toBe("unknown");
  });
});

describe("channel prices", () => {
  const channel = ch("c1", "GoFood", { prices: { v1: 30_000 } });

  test("the provider's price beats the channel list, the list beats nothing, no draft means the catalog price", () => {
    const draft = { channel_id: "c1", external_ref: null, inbound_id: null, prices: { v1: 28_000 } };
    expect(channelPriceOf(draft, channel, "v1")).toBe(28_000);
    expect(channelPriceOf({ ...draft, prices: undefined }, channel, "v1")).toBe(30_000);
    expect(channelPriceOf({ ...draft, prices: undefined }, channel, "v2")).toBeNull();
    expect(channelPriceOf(undefined, channel, "v1")).toBeNull();
  });

  test("a channel price becomes the line's unit price and the totals stay computeOrder's", () => {
    const p = product(1, "Kopi", 20_000);
    const v = p.variants[0];
    const cart = addItem(
      emptyCart(),
      p,
      { ...v, price: 30_000 },
      { id: () => "l1", now: () => new Date(0) },
      2000,
    );
    expect(cart.lines[0]?.unit_price).toBe(30_000);
    expect(totals(cart).total).toBe(60_000);
  });

  test("repriceLines changes unsaved lines only, and returns the same cart when nothing changes", () => {
    const p = product(1, "Kopi", 20_000);
    let cart = addItem(emptyCart(), p, p.variants[0], { id: () => "l1", now: () => new Date(0) });
    const same = repriceLines(
      cart,
      (l) => l.unit_price,
      () => false,
    );
    expect(same).toBe(cart);
    cart = repriceLines(
      cart,
      () => 31_000,
      () => false,
    );
    expect(cart.lines[0]?.unit_price).toBe(31_000);
    expect(
      repriceLines(
        cart,
        () => 5,
        (id) => id === "l1",
      ).lines[0]?.unit_price,
    ).toBe(31_000);
    expect(
      repriceLines(
        cart,
        () => -1,
        () => false,
      ),
    ).toBe(cart);
  });
});

describe("price hooks", () => {
  test("the first usable module price wins; a throwing or invalid hook leaves the catalog price", () => {
    const off = [
      registerPriceHook(() => {
        throw new Error("boom");
      }),
      registerPriceHook(() => -5),
      registerPriceHook((cart, v) => (cart === "c" && v === "v" ? 12_000 : null)),
    ];
    expect(hookedPrice("c", "v")).toBe(12_000);
    expect(hookedPrice("c", "other")).toBeNull();
    for (const u of off) u();
    expect(hookedPrice("c", "v")).toBeNull();
  });
});

describe("drafts", () => {
  test("withDraft sets, replaces, forgets and keeps only the newest", () => {
    let d = withDraft({}, "a", { channel_id: "c1", external_ref: null, inbound_id: null });
    d = withDraft(d, "a", null);
    expect(d).toEqual({});
    for (let i = 0; i < KEEP_DRAFTS + 5; i++)
      d = withDraft(d, `cart${i}`, { channel_id: "c1", external_ref: null, inbound_id: null });
    expect(Object.keys(d)).toHaveLength(KEEP_DRAFTS);
    expect(d.cart0).toBeUndefined();
    expect(d[`cart${KEEP_DRAFTS + 4}`]).toBeDefined();
  });

  test("readDrafts drops entries that are not shaped right", () => {
    const d = readDrafts({
      a: { channel_id: "c1", external_ref: "", prices: { v1: 5, v2: 1.5 }, sent: true },
      b: { channel_id: 5 },
      c: null,
    });
    expect(d).toEqual({
      a: { channel_id: "c1", external_ref: null, inbound_id: null, prices: { v1: 5 }, sent: true },
    });
    expect(readDrafts([1])).toEqual({});
  });

  test("activeChannels hides archived ones and follows the owner's order", () => {
    const list = activeChannels([
      ch("b", "Zeta", { sort: 1 }),
      ch("a", "Alfa", { sort: 1 }),
      ch("c", "Mati", { archived_at: "x" }),
      ch("d", "Awal", { sort: 0 }),
    ]);
    expect(list.map((c) => c.name)).toEqual(["Awal", "Alfa", "Zeta"]);
  });
});

describe("mutations", () => {
  test("a manual order sends the tag only; an incoming order also sends the decision", () => {
    const tag = mutationsFor("o1", { channel_id: "c1", external_ref: "F-1", inbound_id: null });
    expect(tag).toEqual([
      { type: "online.orders.tag", payload: { order_id: "o1", channel_id: "c1", external_ref: "F-1" } },
    ]);
    const both = mutationsFor("o1", { channel_id: "c1", external_ref: null, inbound_id: "in1" });
    expect(both.map((m) => m.type)).toEqual(["online.orders.tag", "online.orders.decide"]);
    expect(both[1]?.payload).toEqual({ inbound_id: "in1", decision: "accepted", order_id: "o1" });
    expect(rejectMutation("in1").payload).toEqual({ inbound_id: "in1", decision: "rejected" });
  });

  test("cleanRef trims, cuts and turns empty into null", () => {
    expect(cleanRef("  ")).toBeNull();
    expect(cleanRef(" F-9 ")).toBe("F-9");
    expect(cleanRef("x".repeat(150))).toHaveLength(100);
  });
});

describe("incoming orders", () => {
  test("can be accepted only when every line is in the catalog and the cart is empty", () => {
    expect(checkAccept(inbound(), new Set(["v1"]), 0)).toEqual({ ok: true });
    expect(checkAccept(inbound(), new Set(["v1"]), 2)).toEqual({ ok: false, reason: "cart_busy" });
    expect(checkAccept(inbound(), new Set(), 0)).toEqual({ ok: false, reason: "unknown_item" });
    expect(
      checkAccept(
        inbound({ lines: [{ name: "x", sku: "", variant_id: null, qty_milli: 1000, unit_price: 1 }] }),
        new Set(["v1"]),
        0,
      ),
    ).toEqual({ ok: false, reason: "unknown_item" });
  });

  test("one variant on two lines: the same price is fine, different prices cannot be accepted", () => {
    const l = (price: number) => ({
      name: "Kopi",
      sku: "SKU-1",
      variant_id: "v1",
      qty_milli: 1000,
      unit_price: price,
    });
    expect(conflictingPrices(inbound({ lines: [l(25_000), l(25_000)] }))).toBe(false);
    expect(checkAccept(inbound({ lines: [l(25_000), l(25_000)] }), new Set(["v1"]), 0)).toEqual({ ok: true });
    expect(conflictingPrices(inbound({ lines: [l(25_000), l(20_000)] }))).toBe(true);
    expect(checkAccept(inbound({ lines: [l(25_000), l(20_000)] }), new Set(["v1"]), 0)).toEqual({
      ok: false,
      reason: "ambiguous_price",
    });
  });

  test("the provider's unit prices go into the cart's draft", () => {
    expect(inboundPrices(inbound())).toEqual({ v1: 25_000 });
  });
});

describe("settlement method", () => {
  const methods: PaymentMethod[] = [
    { id: "1", code: "saldo_gofood", name: "Saldo GoFood", kind: "manual", sort: 1 },
    { id: "2", code: "cash", name: "Tunai", kind: "cash", sort: 0 },
  ];
  test("only a manual method this till has is offered", () => {
    expect(settlementMethod(ch("c1", "GoFood", { payment_method_code: "saldo_gofood" }), methods)?.name).toBe(
      "Saldo GoFood",
    );
    expect(settlementMethod(ch("c1", "GoFood", { payment_method_code: "cash" }), methods)).toBeNull();
    expect(settlementMethod(ch("c1", "GoFood"), methods)).toBeNull();
    expect(settlementMethod(undefined, methods)).toBeNull();
  });
});

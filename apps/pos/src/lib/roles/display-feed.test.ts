import { describe, expect, test } from "bun:test";
import type { DisplayApi, DisplayState } from "../api/display";
import type { Cart } from "../cashier/types";
import { DisplayFeed } from "./display-feed";

const cart = (id = "c1", price = 10_000): Cart =>
  ({
    id,
    number: "KMG-K1-261208-0001",
    identity: { business_id: "b", outlet_id: "o", device_id: "d", outlet_code: "KMG", device_code: "K1" },
    created_by: "m",
    created_at: "2026-12-08T10:00:00Z",
    order_type: "dine_in",
    pricing: {
      tax_rate_bp: 0,
      tax_inclusive: false,
      tax_includes_service: false,
      service_charge_bp: 0,
      service_order_types: [],
      rounding_mode: "none",
      rounding_unit: 1,
    },
    lines: [
      {
        id: "l1",
        product_id: "p",
        variant_id: "v",
        product_name: "Kopi",
        variant_name: "",
        category_id: null,
        qty_milli: 1000,
        unit_price: price,
        tax_exempt: false,
        note: "",
        status: "active",
        created_at: "2026-12-08T10:00:00Z",
      },
    ],
  }) as unknown as Cart;

function setup(displays: number | null = 1) {
  const sent: DisplayState[] = [];
  const queue: Array<{ fn: () => void; at: number }> = [];
  let now = 0;
  let answer = displays;
  const api: DisplayApi = {
    publish: async (s) => {
      sent.push(s);
      return answer;
    },
    hello: async () => true,
    queue: async () => null,
  };
  const feed = new DisplayFeed({
    api,
    now: () => now,
    after: (fn, ms) => {
      const item = { fn, at: now + ms };
      queue.push(item);
      return () => {
        const i = queue.indexOf(item);
        if (i >= 0) queue.splice(i, 1);
      };
    },
  });
  const run = async (advance: number): Promise<void> => {
    now += advance;
    for (const item of queue.filter((q) => q.at <= now).sort((a, b) => a.at - b.at)) {
      queue.splice(queue.indexOf(item), 1);
      item.fn();
      await Promise.resolve();
      await Promise.resolve();
    }
  };
  return { feed, sent, run, setAnswer: (n: number | null) => (answer = n) };
}

describe("DisplayFeed", () => {
  test("a change is published once, after a short quiet time", async () => {
    const t = setup();
    t.feed.setCart(cart());
    t.feed.setCart(cart("c1", 12_000));
    expect(t.sent).toHaveLength(0);
    await t.run(200);
    expect(t.sent).toHaveLength(1);
    expect(t.sent[0]?.total).toBe(12_000);
  });

  test("the same state is not sent again", async () => {
    const t = setup();
    t.feed.setCart(cart());
    await t.run(200);
    t.feed.setCart(cart());
    await t.run(200);
    expect(t.sent).toHaveLength(1);
  });

  test("the QR shows while a bill waits, then the cart returns", async () => {
    const t = setup();
    t.feed.setCart(cart());
    t.feed.setQris("0002");
    await t.run(200);
    expect(t.sent.at(-1)?.phase).toBe("qris");
    t.feed.setQris(null);
    await t.run(200);
    expect(t.sent.at(-1)?.phase).toBe("cart");
  });

  test("paid shows thanks with the change; the next cart ends it", async () => {
    const t = setup();
    t.feed.setCart(cart());
    t.feed.setPaid("c1", 2500);
    t.feed.setCart(null);
    await t.run(200);
    expect(t.sent.at(-1)).toEqual({ phase: "thanks", change: 2500 });
    t.feed.setCart(cart("c2"));
    await t.run(200);
    expect(t.sent.at(-1)?.phase).toBe("cart");
  });

  test("thanks goes back to the welcome screen on its own", async () => {
    const t = setup();
    t.feed.setPaid("c1", 0);
    await t.run(200);
    expect(t.sent.at(-1)?.phase).toBe("thanks");
    await t.run(9_000);
    await t.run(200);
    expect(t.sent.at(-1)?.phase).toBe("idle");
  });

  test("with no display paired it stops publishing until a probe or a hello", async () => {
    const t = setup(0);
    t.feed.setCart(cart());
    await t.run(200);
    expect(t.sent).toHaveLength(1); // the first publish learns there is no display
    t.feed.setCart(cart("c1", 11_000));
    await t.run(200);
    expect(t.sent).toHaveLength(1);
    await t.run(60_000);
    t.feed.setCart(cart("c1", 13_000));
    await t.run(200);
    expect(t.sent).toHaveLength(2); // the probe after a minute
    t.setAnswer(1);
    t.feed.republish();
    await t.run(200);
    expect(t.sent).toHaveLength(3); // hello
  });

  test("a publish with no answer is tried again, so the display never keeps an old cart (review p3)", async () => {
    const t = setup(null);
    t.feed.setCart(cart());
    await t.run(200);
    expect(t.sent).toHaveLength(1);
    t.setAnswer(1);
    await t.run(2_100);
    await t.run(200);
    expect(t.sent.length).toBeGreaterThanOrEqual(2);
    expect(t.sent.at(-1)?.phase).toBe("cart");
  });

  test("a cart on screen is published again every minute (keepalive)", async () => {
    const t = setup();
    t.feed.setCart(cart());
    await t.run(200);
    const before = t.sent.length;
    await t.run(60_000);
    await t.run(200);
    expect(t.sent.length).toBe(before + 1);
  });

  test("an offline cashier forgets the failure and keeps selling", async () => {
    const t = setup(null);
    t.feed.setCart(cart());
    await t.run(200);
    t.setAnswer(1);
    t.feed.setCart(cart("c1", 11_000));
    await t.run(200);
    expect(t.sent.at(-1)?.total).toBe(11_000);
  });
});

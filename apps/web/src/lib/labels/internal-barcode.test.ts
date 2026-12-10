import { describe, expect, test } from "bun:test";
import { isEan13 } from "@pos/ui/barcode";
import type { Product } from "../catalog/summary.js";
import { assignInternalBarcode, codeFree, type InternalApi, randomDigits } from "./internal-barcode.js";

const product = (barcode: string | null, sku = "S-1"): Product =>
  ({
    id: "p1",
    name: "Kopi",
    variants: [{ id: "v1", name: "Biasa", is_default: true, sku, barcode, price: 1000, archived: false }],
  }) as unknown as Product;

// A deterministic source: digits 0..9 repeating.
const counting = (start: number) => {
  let n = start;
  return (bytes: Uint8Array) => {
    for (let i = 0; i < bytes.length; i++) bytes[i] = n++ % 250;
    return bytes;
  };
};

describe("randomDigits", () => {
  test("gives the count asked, digits only, and skips bytes that would bias a digit", () => {
    expect(randomDigits(11, () => new Uint8Array(22).fill(255).map((_, i) => (i < 11 ? 255 : 7)))).toBe(
      "77777777777",
    );
    const real = randomDigits(11);
    expect(real).toMatch(/^\d{11}$/);
  });
});

describe("assignInternalBarcode", () => {
  test("saves a valid EAN-13 starting with 2 when nothing uses it", async () => {
    const saved: unknown[] = [];
    const api = {
      listProducts: async () => ({ ok: true, data: { items: [] }, etag: null }),
      getProduct: async () => ({ ok: true, data: product(null), etag: 'W/"1"' }),
      updateVariant: async (...args: unknown[]) => {
        saved.push(args);
        return { ok: true, data: product("x"), etag: null };
      },
    } as unknown as InternalApi;
    const r = await assignInternalBarcode(api, "p1", "v1", counting(3));
    expect(r.ok).toBe(true);
    const [productId, variantId, body, etag] = saved[0] as [string, string, { barcode: string }, string];
    expect([productId, variantId, etag]).toEqual(["p1", "v1", 'W/"1"']);
    expect(body.barcode[0]).toBe("2");
    expect(isEan13(body.barcode)).toBe(true);
  });

  test("a code another variant already has is skipped and another is tried", async () => {
    let calls = 0;
    const tried: string[] = [];
    const api = {
      listProducts: async (filter: { q?: string }) => {
        calls++;
        tried.push(filter.q ?? "");
        // The first code is taken by an existing variant.
        return { ok: true, data: { items: calls === 1 ? [product(filter.q ?? null)] : [] }, etag: null };
      },
      getProduct: async () => ({ ok: true, data: product(null), etag: null }),
      updateVariant: async (_p: string, _v: string, body: { barcode: string }) => ({
        ok: true,
        data: product(body.barcode),
        etag: null,
      }),
    } as unknown as InternalApi;
    const r = await assignInternalBarcode(api, "p1", "v1", counting(1));
    expect(r.ok).toBe(true);
    expect(calls).toBe(2);
    expect(tried[0]).not.toBe(tried[1]);
  });

  test("after five taken codes it gives up with barcode_unavailable", async () => {
    const api = {
      listProducts: async (filter: { q?: string }) => ({
        ok: true,
        data: { items: [product(filter.q ?? null)] },
        etag: null,
      }),
      getProduct: async () => {
        throw new Error("not reached");
      },
      updateVariant: async () => {
        throw new Error("not reached");
      },
    } as unknown as InternalApi;
    const r = await assignInternalBarcode(api, "p1", "v1", counting(1));
    expect(r.ok).toBe(false);
    if (!r.ok) expect(r.problem.code).toBe("barcode_unavailable");
  });

  test("a failed search is returned as is", async () => {
    const api = {
      listProducts: async () => ({ ok: false, problem: { status: 0, code: "" } }),
    } as unknown as InternalApi;
    const r = await assignInternalBarcode(api, "p1", "v1");
    expect(r.ok).toBe(false);
  });

  test("codeFree looks at barcode and SKU", () => {
    expect(codeFree([product("200"), product(null, "300")], "200")).toBe(false);
    expect(codeFree([product("200"), product(null, "300")], "300")).toBe(false);
    expect(codeFree([product("200")], "400")).toBe(true);
  });
});

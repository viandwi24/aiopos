import { describe, expect, test } from "bun:test";
import type { ApiClient } from "@pos/contracts";
import { loadMenu, sendOrder, simulatePay } from "./view.js";

/** A client that answers every call with one canned response (only what view.ts reads of it). */
function client(status: number, body: unknown, headers: Record<string, string> = {}): ApiClient {
  const answer = async () => {
    const response = new Response(null, { status, headers });
    return status < 400 ? { data: body, response } : { error: body, response };
  };
  return { GET: answer, POST: answer } as unknown as ApiClient;
}

describe("the public order page reads the API's answers", () => {
  test("an expired QR is its own state, not 'unknown'", async () => {
    expect(await loadMenu(client(404, { code: "qr_expired" }), "t")).toEqual({ kind: "expired" });
    expect(await loadMenu(client(404, { code: "qr_not_found" }), "t")).toEqual({ kind: "not_found" });
    expect((await sendOrder(client(404, { code: "qr_expired" }), "t", "id", [], "", "")).kind).toBe(
      "expired",
    );
  });

  test("a payment provider that is down says so; a 429 keeps its Retry-After", async () => {
    expect((await sendOrder(client(409, { code: "pay_now_unavailable" }), "t", "id", [], "", "")).kind).toBe(
      "pay_unavailable",
    );
    expect(await loadMenu(client(429, {}, { "Retry-After": "7" }), "t")).toEqual({
      kind: "rate_limited",
      retryAfter: 7,
    });
  });

  test("the mock's pay button answers with the order, and failures are states", async () => {
    const order = { id: "o", status: "pending" };
    expect(await simulatePay(client(200, order), "t", "o")).toEqual({ kind: "ok", order: order as never });
    expect(await simulatePay(client(404, {}), "t", "o")).toEqual({ kind: "error" });
  });
});

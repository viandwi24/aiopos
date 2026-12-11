import { describe, expect, test } from "bun:test";
import { makeIntentApi, readIntent } from "./payment-intents";

const INTENT = {
  id: "i-1",
  order_id: "o-1",
  method_code: "qris",
  amount: 50_000,
  status: "pending",
  qr_payload: "000201",
  expires_at: "2026-06-01T10:15:00Z",
  captured_at: null,
  captured_amount: null,
  payment_id: null,
};

function fake(status: number, body: unknown = INTENT) {
  const calls: Request[] = [];
  const f = async (req: Request) => {
    calls.push(req.clone());
    return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
  };
  const api = makeIntentApi({ baseUrl: "http://x/v1", readToken: async () => "tok", fetch: f as never });
  return { api, calls };
}

describe("payment intents API", () => {
  test("create posts the body with the id as Idempotency-Key and the device token", async () => {
    const { api, calls } = fake(201);
    const r = await api.create({
      id: "i-1",
      order_id: "o-1",
      method_code: "qris",
      amount: 50_000,
      actor_id: "m-1",
    });
    expect(r).toMatchObject({ ok: true, intent: { id: "i-1", status: "pending", qr_payload: "000201" } });
    expect(calls[0].method).toBe("POST");
    expect(new URL(calls[0].url).pathname).toBe("/v1/payment-intents");
    expect(calls[0].headers.get("Idempotency-Key")).toBe("i-1");
    expect(calls[0].headers.get("Authorization")).toBe("Bearer tok");
    expect(await calls[0].json()).toEqual({
      id: "i-1",
      order_id: "o-1",
      method_code: "qris",
      amount: 50_000,
      actor_id: "m-1",
    });
  });

  test("a resend that answers 200 is the same bill", async () => {
    const { api } = fake(200);
    expect(
      await api.create({ id: "i-1", order_id: "o-1", method_code: "qris", amount: 50_000, actor_id: "m" }),
    ).toMatchObject({ ok: true });
  });

  test("get and cancel use the intent path; captured_amount is read", async () => {
    const paid = { ...INTENT, status: "captured", captured_amount: 49_000 };
    const { api, calls } = fake(200, paid);
    expect(await api.get("i-1")).toMatchObject({
      ok: true,
      intent: { status: "captured", captured_amount: 49_000 },
    });
    await api.cancel("i-1");
    await api.renew("i-1");
    expect(calls.map((c) => `${c.method} ${new URL(c.url).pathname}`)).toEqual([
      "GET /v1/payment-intents/i-1",
      "POST /v1/payment-intents/i-1/cancel",
      "POST /v1/payment-intents/i-1/renew-qr",
    ]);
  });

  test("qr_expires_at is read when the server sends it, null otherwise", () => {
    expect(readIntent({ ...INTENT, qr_expires_at: "2026-06-01T10:03:00Z" })?.qr_expires_at).toBe(
      "2026-06-01T10:03:00Z",
    );
    expect(readIntent({ ...INTENT, qr_expires_at: null })?.qr_expires_at).toBeNull();
    expect(readIntent(INTENT)?.qr_expires_at).toBeNull();
  });

  test("definite refusal codes get their own reason, other 422 stay refused", async () => {
    const input = { id: "i", order_id: "o", method_code: "qris", amount: 1, actor_id: "m" };
    const code = (c: string) => ({ code: c, title: "x" });
    expect(await fake(422, code("payment_account_not_ready")).api.create(input)).toEqual({
      ok: false,
      reason: "not_ready",
    });
    expect(await fake(422, code("payment_method_unsupported")).api.create(input)).toEqual({
      ok: false,
      reason: "unsupported",
    });
    expect(await fake(422, code("unknown_actor")).api.create(input)).toEqual({
      ok: false,
      reason: "refused",
    });
  });

  test("status codes become reasons", async () => {
    const p = { title: "x" };
    const input = { id: "i", order_id: "o", method_code: "qris", amount: 1, actor_id: "m" };
    expect(await fake(503, p).api.create(input)).toEqual({ ok: false, reason: "unavailable" });
    expect(await fake(422, p).api.create(input)).toEqual({ ok: false, reason: "refused" });
    expect(await fake(409, p).api.create(input)).toEqual({ ok: false, reason: "refused" });
    expect(await fake(404, p).api.get("i")).toEqual({ ok: false, reason: "not_found" });
    expect(await fake(500, p).api.get("i")).toEqual({ ok: false, reason: "failed" });
  });

  test("no answer is offline, and so is a missing token", async () => {
    const down = makeIntentApi({
      baseUrl: "http://x/v1",
      readToken: async () => "tok",
      fetch: (async () => {
        throw new TypeError("network");
      }) as never,
    });
    expect(await down.get("i")).toEqual({ ok: false, reason: "offline" });
    const noToken = makeIntentApi({ baseUrl: "http://x/v1", readToken: async () => undefined });
    expect(await noToken.get("i")).toEqual({ ok: false, reason: "offline" });
  });

  test("an answer that is not a bill is a failure", () => {
    expect(readIntent({ id: "i", status: "weird" })).toBeNull();
    expect(readIntent(null)).toBeNull();
  });
});

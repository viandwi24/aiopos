import { describe, expect, test } from "bun:test";
import { makePublicClient, type PairFailure, type PairInput, pairDevice } from "./pair";

const INPUT: PairInput = { code: "482913", name: "Tablet depan", platform: "web" };
const UUID = (n: number) => `0193a6f2-9000-7000-8000-${String(n).padStart(12, "0")}`;

const RESULT = {
  device_id: UUID(1),
  device_code: "K2",
  device_token: "pdv_token_for_the_test",
  business_id: UUID(2),
  outlet_id: UUID(3),
  outlet_code: "KMG",
  cash_drawer_id: UUID(4),
};

function answer(status: number, body: unknown, headers: Record<string, string> = {}): typeof fetch {
  return (async () =>
    new Response(JSON.stringify(body), {
      status,
      headers: {
        "Content-Type": status >= 400 ? "application/problem+json" : "application/json",
        ...headers,
      },
    })) as unknown as typeof fetch;
}

const pair = (f: typeof fetch) => pairDevice(makePublicClient("http://api.test/v1", f), INPUT);
const problem = (code: string, status = 422) => ({ title: code, status, code });

describe("pairing a device", () => {
  test("sends the code, platform and name to POST /v1/devices/pair", async () => {
    let seen: { url: string; method: string; body: unknown; auth: string | null } | undefined;
    const f = (async (input: Request) => {
      seen = {
        url: input.url,
        method: input.method,
        body: await input.clone().json(),
        auth: input.headers.get("Authorization"),
      };
      return new Response(JSON.stringify(RESULT), {
        status: 201,
        headers: { "Content-Type": "application/json" },
      });
    }) as unknown as typeof fetch;
    const out = await pair(f);
    expect(out.ok).toBe(true);
    expect(seen?.url).toBe("http://api.test/v1/devices/pair");
    expect(seen?.method).toBe("POST");
    expect(seen?.body).toEqual({ code: "482913", platform: "web", name: "Tablet depan" });
    expect(seen?.auth).toBeNull();
  });

  test("a good answer becomes the device identity and the token", async () => {
    const out = await pair(answer(201, RESULT));
    expect(out).toEqual({
      ok: true,
      token: "pdv_token_for_the_test",
      identity: {
        business_id: UUID(2),
        outlet_id: UUID(3),
        device_id: UUID(1),
        outlet_code: "KMG",
        device_code: "K2",
      },
    });
  });

  test("an answer without a valid outlet_code is refused, no made-up receipt prefix", async () => {
    const { outlet_code: _drop, ...none } = RESULT;
    expect(await pair(answer(201, none))).toEqual({ ok: false, reason: "unexpected" });
    expect(await pair(answer(201, { ...RESULT, outlet_code: "kmg" }))).toEqual({
      ok: false,
      reason: "unexpected",
    });
    expect(await pair(answer(201, { ...RESULT, outlet_code: "TOOLONG" }))).toEqual({
      ok: false,
      reason: "unexpected",
    });
  });

  test.each([
    ["pairing_code_invalid", "invalid"],
    ["pairing_code_expired", "expired"],
    ["pairing_code_used", "used"],
    ["device_limit", "limit"],
    ["something_new", "unexpected"],
  ])("422 %s is told apart as %s", async (code, reason) => {
    expect(await pair(answer(422, problem(code)))).toEqual({ ok: false, reason: reason as PairFailure });
  });

  test("429 says too many tries and keeps Retry-After", async () => {
    expect(await pair(answer(429, problem("rate_limited", 429), { "Retry-After": "420" }))).toEqual({
      ok: false,
      reason: "too_many",
      retryAfter: 420,
    });
    expect(await pair(answer(429, problem("rate_limited", 429)))).toEqual({ ok: false, reason: "too_many" });
  });

  test("no network is offline, a 5xx is server, not mixed up", async () => {
    const down = (async () => {
      throw new TypeError("Failed to fetch");
    }) as unknown as typeof fetch;
    expect(await pair(down)).toEqual({ ok: false, reason: "offline" });
    expect(await pair(answer(503, problem("unavailable", 503)))).toEqual({ ok: false, reason: "server" });
  });

  test("an answer without a token is refused, not stored half empty", async () => {
    const { device_token: _drop, ...noToken } = RESULT;
    expect(await pair(answer(201, noToken))).toEqual({ ok: false, reason: "unexpected" });
    expect(await pair(answer(201, { ...RESULT, device_token: "" }))).toEqual({
      ok: false,
      reason: "unexpected",
    });
    expect(await pair(answer(201, {}))).toEqual({ ok: false, reason: "unexpected" });
  });
});

describe("the role and the exit PIN hash (PKG-02)", () => {
  test("a kiosk keeps the hash of its exit PIN; any other role never does", async () => {
    const kiosk = await pair(
      answer(201, { ...RESULT, role: "kiosk", exit_pin_hash: "$argon2id$v=19$m=64,t=1,p=1$c2FsdA$aGFzaA" }),
    );
    expect(kiosk.ok && kiosk.identity.role).toBe("kiosk");
    expect(kiosk.ok && kiosk.exitPinHash).toBe("$argon2id$v=19$m=64,t=1,p=1$c2FsdA$aGFzaA");
    const display = await pair(answer(201, { ...RESULT, role: "customer_display", exit_pin_hash: "x" }));
    expect(display.ok && display.exitPinHash).toBeUndefined();
    const till = await pair(answer(201, RESULT));
    expect(till.ok && till.identity.role).toBeUndefined();
  });
});

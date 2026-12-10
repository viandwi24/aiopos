import { describe, expect, test } from "bun:test";
import { makeOwnerClient, OwnerEnrollment } from "./enroll";

const UUID = (n: number) => `0193a6f2-9000-7000-8000-${String(n).padStart(12, "0")}`;
const RESULT = {
  device_id: UUID(1),
  device_code: "K1",
  device_token: "pdv_token_for_the_test",
  business_id: UUID(2),
  outlet_id: UUID(3),
  outlet_code: "KMG",
  cash_drawer_id: UUID(4),
};
const json = (status: number, body: unknown) =>
  new Response(status === 204 ? null : JSON.stringify(body), {
    status,
    headers: { "Content-Type": status >= 400 ? "application/problem+json" : "application/json" },
  });

function server(routes: Record<string, (req: Request) => Response>) {
  const seen: Request[] = [];
  const f = (async (req: Request) => {
    seen.push(req);
    const key = `${req.method} ${new URL(req.url).pathname.replace("/v1", "")}`;
    return routes[key]?.(req) ?? json(404, { code: "not_found" });
  }) as unknown as typeof fetch;
  return { enrollment: new OwnerEnrollment(makeOwnerClient("http://api.test/v1", f)), seen };
}

const signedIn = {
  "POST /auth/login": () => json(204, null),
  "GET /auth/session": () =>
    json(200, {
      csrf_token: "csrf-1",
      businesses: [{ id: UUID(2), name: "Warung Bu Sari", role: "owner", member_id: UUID(9) }],
    }),
  "GET /outlets": () => json(200, { items: [{ id: UUID(3), name: "Kemang", code: "KMG" }] }),
  "POST /auth/logout": () => json(204, null),
};

describe("K1 without a code (US-013)", () => {
  test("sign in, list outlets, enroll with the session's CSRF token and the business header", async () => {
    const { enrollment, seen } = server({ ...signedIn, "POST /devices/enroll": () => json(201, RESULT) });
    const s = await enrollment.signIn("sari@example.test", "secret-for-test");
    expect(s).toEqual({
      ok: true,
      businesses: [{ id: UUID(2), name: "Warung Bu Sari", role: "owner", memberId: UUID(9) }],
    });
    expect(await enrollment.outlets(UUID(2))).toEqual({
      ok: true,
      outlets: [{ id: UUID(3), name: "Kemang", code: "KMG" }],
    });
    const r = await enrollment.enroll(UUID(2), { outlet_id: UUID(3), name: "Tablet depan", platform: "web" });
    expect(r).toMatchObject({
      ok: true,
      token: RESULT.device_token,
      identity: { device_code: "K1", outlet_code: "KMG" },
    });
    const enroll = seen.find((x) => x.url.endsWith("/devices/enroll"));
    expect(enroll?.headers.get("X-CSRF-Token")).toBe("csrf-1");
    expect(enroll?.headers.get("X-Business-Id")).toBe(UUID(2));
    expect(enroll?.credentials).toBe("include");
    await enrollment.signOut();
    expect(seen.at(-1)?.url).toEndWith("/auth/logout");
  });

  test("the owner PIN goes through PATCH /staff/{id} with the CSRF token, and the PIN is not echoed back", async () => {
    const { enrollment, seen } = server({
      ...signedIn,
      [`PATCH /staff/${UUID(9)}`]: () => json(200, { id: UUID(9), has_pin: true }),
    });
    await enrollment.signIn("a", "b");
    expect(await enrollment.setPin(UUID(2), UUID(9), "482913")).toEqual({ ok: true });
    const req = seen.find((x) => x.method === "PATCH");
    expect(req?.headers.get("X-CSRF-Token")).toBe("csrf-1");
    expect(req?.headers.get("X-Business-Id")).toBe(UUID(2));
    expect(await req?.clone().json()).toEqual({ pin: "482913" });
  });

  test("PIN failures map to reasons the screen can say", async () => {
    const f = (status: number, code: string) =>
      server({ ...signedIn, [`PATCH /staff/${UUID(9)}`]: () => json(status, { code, status }) }).enrollment;
    expect(await f(422, "pin_length").setPin(UUID(2), UUID(9), "1234")).toEqual({
      ok: false,
      reason: "length",
    });
    expect(await f(409, "pin_taken").setPin(UUID(2), UUID(9), "482913")).toEqual({
      ok: false,
      reason: "taken",
    });
    expect(await f(403, "reauth_required").setPin(UUID(2), UUID(9), "482913")).toEqual({
      ok: false,
      reason: "reauth",
    });
    expect(await f(403, "forbidden").setPin(UUID(2), UUID(9), "482913")).toEqual({
      ok: false,
      reason: "forbidden",
    });
  });

  test("an owner who already has a PIN skips the step", async () => {
    const withPin = server({
      ...signedIn,
      "GET /staff": () => json(200, { items: [{ id: UUID(9), has_pin: true }] }),
    });
    expect(await withPin.enrollment.hasPin(UUID(2), UUID(9))).toBe("yes");
    const without = server({
      ...signedIn,
      "GET /staff": () => json(200, { items: [{ id: UUID(9), has_pin: false }] }),
    });
    expect(await without.enrollment.hasPin(UUID(2), UUID(9))).toBe("no");
    const down = server({ ...signedIn, "GET /staff": () => json(500, {}) });
    expect(await down.enrollment.hasPin(UUID(2), UUID(9))).toBe("unknown");
    const denied = server({ ...signedIn, "GET /staff": () => json(403, {}) });
    expect(await denied.enrollment.hasPin(UUID(2), UUID(9))).toBe("unknown");
  });

  test("a session left behind is ended on the next owner screen, and a lost logout is tried twice", async () => {
    const stale = server({ ...signedIn });
    await stale.enrollment.clearStale();
    expect(stale.seen.map((r) => new URL(r.url).pathname)).toEqual(["/v1/auth/session", "/v1/auth/logout"]);
    let calls = 0;
    const flaky = server({
      ...signedIn,
      "POST /auth/logout": () => (++calls === 1 ? json(503, {}) : json(204, null)),
    });
    await flaky.enrollment.signIn("a", "b");
    await flaky.enrollment.signOut();
    expect(calls).toBe(2);
    const none = server({ "GET /auth/session": () => json(401, {}) });
    await none.enrollment.clearStale();
    expect(none.seen).toHaveLength(1);
  });

  test("an outlet that already has a device answers not_first; the owner is sent to the pairing code", async () => {
    const { enrollment } = server({
      ...signedIn,
      "POST /devices/enroll": () => json(409, { code: "enroll_not_first", status: 409, title: "x" }),
    });
    await enrollment.signIn("a", "b");
    expect(await enrollment.enroll(UUID(2), { outlet_id: UUID(3), name: "T", platform: "web" })).toEqual({
      ok: false,
      reason: "not_first",
    });
  });

  test("wrong password, rate limit and no network", async () => {
    expect(await server({ "POST /auth/login": () => json(401, {}) }).enrollment.signIn("a", "b")).toEqual({
      ok: false,
      reason: "wrong",
    });
    const limited = server({
      "POST /auth/login": () => new Response(null, { status: 429, headers: { "Retry-After": "30" } }),
    });
    expect(await limited.enrollment.signIn("a", "b")).toEqual({
      ok: false,
      reason: "too_many",
      retryAfter: 30,
    });
    const offline = new OwnerEnrollment(
      makeOwnerClient("http://api.test/v1", (async () => {
        throw new TypeError("net");
      }) as unknown as typeof fetch),
    );
    expect(await offline.signIn("a", "b")).toEqual({ ok: false, reason: "offline" });
  });

  test("a member without device.manage cannot list outlets", async () => {
    const { enrollment } = server({ ...signedIn, "GET /outlets": () => json(403, { code: "forbidden" }) });
    await enrollment.signIn("a", "b");
    expect(await enrollment.outlets(UUID(2))).toEqual({ ok: false, reason: "forbidden" });
  });
});

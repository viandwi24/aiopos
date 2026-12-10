// K1 without a code (US-013, docs/specs/tenancy.md): the owner signs in on the tablet with the account they
// registered with, picks the business and the outlet, and `POST /v1/devices/enroll` pairs this tablet as the
// outlet's first cashier device. Allowed only while the outlet has no active device (`enroll_not_first`); later
// tablets use the 6-digit code. Network code lives in src/lib/api (apps/pos/AGENTS.md); screens get outcomes.
//
// The owner's session is a cookie of the API (HttpOnly, SameSite=Lax), so every call goes with credentials and
// the change calls carry the CSRF token from `GET /auth/session`. After enrolling (or giving up) the session is
// ended: a cashier tablet keeps only the device token, never an owner session (CORE-04 rule 5).

import { type ApiClient, createApiClient } from "@pos/contracts";
import type { DevicePlatform } from "../device/platform";
import { type PairOutcome, readPairResult } from "./pair";

export type SignInFailure = "wrong" | "too_many" | "blocked" | "offline" | "server" | "unexpected";
export type EnrollFailure =
  | "not_first" // 409 enroll_not_first: the outlet already has a device; use a pairing code
  | "forbidden" // 403: this account may not manage devices of that business or outlet
  | "not_found"
  | "limit"
  | "offline"
  | "server"
  | "unexpected";

export interface OwnerBusiness {
  id: string;
  name: string;
  role: string;
  /** The account's own staff id in this business; the PIN is set on it. */
  memberId: string | null;
}

export type PinFailure =
  | "length" // 422 pin_length: the owner PIN has exactly 6 digits
  | "taken" // 409 pin_taken
  | "forbidden"
  | "reauth" // the session is too old to change a PIN: sign in again
  | "offline"
  | "server"
  | "unexpected";

export interface OwnerOutlet {
  id: string;
  name: string;
  code: string;
}

/** A client that sends the API's session cookie. Pass `fetch` in tests. */
export function makeOwnerClient(baseUrl: string, fetchImpl?: typeof fetch): ApiClient {
  const send = fetchImpl ?? ((req: Request) => globalThis.fetch(req));
  return createApiClient(baseUrl, {
    fetch: (req: Request) => send(new Request(req, { credentials: "include" })),
  });
}

const problemCode = (e: unknown): string | undefined => {
  const c = (e as { code?: unknown } | undefined)?.code;
  return typeof c === "string" ? c : undefined;
};

/** One signed-in owner on this tablet, for the length of the enroll screen. */
export class OwnerEnrollment {
  private csrf = "";

  constructor(private readonly client: ApiClient) {}

  /** Sign in, then read the businesses this account can reach. */
  async signIn(
    login: string,
    password: string,
  ): Promise<
    { ok: true; businesses: OwnerBusiness[] } | { ok: false; reason: SignInFailure; retryAfter?: number }
  > {
    const res = await this.client.POST("/auth/login", { body: { login, password } }).catch(() => null);
    if (!res) return { ok: false, reason: "offline" };
    const status = res.response.status;
    if (status === 401) return { ok: false, reason: "wrong" };
    if (status === 403) return { ok: false, reason: "blocked" };
    if (status === 429) {
      const wait = Number(res.response.headers.get("Retry-After"));
      return { ok: false, reason: "too_many", ...(wait > 0 ? { retryAfter: wait } : {}) };
    }
    if (status >= 500) return { ok: false, reason: "server" };
    if (status !== 204 && status !== 200) return { ok: false, reason: "unexpected" };
    const session = await this.client.GET("/auth/session").catch(() => null);
    if (!session) return { ok: false, reason: "offline" };
    const d = session.data;
    if (!session.response.ok || !d || typeof d.csrf_token !== "string")
      return { ok: false, reason: "unexpected" };
    this.csrf = d.csrf_token;
    return {
      ok: true,
      businesses: (d.businesses ?? []).map((b) => ({
        id: b.id,
        name: b.name,
        role: b.role,
        memberId: typeof b.member_id === "string" ? b.member_id : null,
      })),
    };
  }

  /** Outlets of a business this account may set devices up for (`device.manage`). */
  async outlets(
    businessId: string,
  ): Promise<{ ok: true; outlets: OwnerOutlet[] } | { ok: false; reason: EnrollFailure }> {
    const res = await this.client
      .GET("/outlets", { params: { header: { "X-Business-Id": businessId } } })
      .catch(() => null);
    if (!res) return { ok: false, reason: "offline" };
    if (res.response.status === 403) return { ok: false, reason: "forbidden" };
    if (res.response.status >= 500) return { ok: false, reason: "server" };
    if (!res.response.ok || !res.data) return { ok: false, reason: "unexpected" };
    return { ok: true, outlets: res.data.items.map((o) => ({ id: o.id, name: o.name, code: o.code })) };
  }

  /** Pair this tablet as the outlet's first device. The answer carries the device token once. */
  async enroll(
    businessId: string,
    input: { outlet_id: string; name: string; platform: DevicePlatform; appVersion?: string },
  ): Promise<PairOutcome | { ok: false; reason: EnrollFailure }> {
    const res = await this.client
      .POST("/devices/enroll", {
        params: { header: { "X-Business-Id": businessId } },
        headers: { "X-CSRF-Token": this.csrf },
        body: {
          outlet_id: input.outlet_id,
          name: input.name,
          platform: input.platform,
          ...(input.appVersion ? { app_version: input.appVersion } : {}),
        },
      })
      .catch(() => null);
    if (!res) return { ok: false, reason: "offline" };
    const status = res.response.status;
    if (status === 201 || status === 200) return readPairResult(res.data);
    if (status === 409) return { ok: false, reason: "not_first" };
    if (status === 403) return { ok: false, reason: "forbidden" };
    if (status === 404) return { ok: false, reason: "not_found" };
    if (status === 422)
      return { ok: false, reason: problemCode(res.error) === "device_limit" ? "limit" : "unexpected" };
    if (status >= 500) return { ok: false, reason: "server" };
    return { ok: false, reason: "unexpected" };
  }

  /**
   * Whether the owner already has a PIN in this business (set in the admin earlier), so the step can be skipped.
   * "unknown" when the answer did not come: the screen asks again instead of assuming there is none, because a
   * new PIN would overwrite the old one.
   */
  async hasPin(businessId: string, memberId: string): Promise<"yes" | "no" | "unknown"> {
    const res = await this.client
      .GET("/staff", { params: { header: { "X-Business-Id": businessId } } })
      .catch(() => null);
    if (!res?.response.ok || !res.data) return "unknown";
    const me = res.data.items?.find((s) => s.id === memberId);
    if (!me) return "unknown";
    return me.has_pin === true ? "yes" : "no";
  }

  /**
   * Set the owner's own PIN through the same call the admin uses (`PATCH /staff/{id}`, docs/specs/staff.md rule 8).
   * The server hashes it, checks length (6 digits for an owner) and uniqueness, and audits the change; the PIN is
   * never kept here.
   */
  async setPin(
    businessId: string,
    memberId: string,
    pin: string,
  ): Promise<{ ok: true } | { ok: false; reason: PinFailure }> {
    const res = await this.client
      .PATCH("/staff/{staff_id}", {
        params: { header: { "X-Business-Id": businessId }, path: { staff_id: memberId } },
        headers: { "X-CSRF-Token": this.csrf },
        body: { pin },
      })
      .catch(() => null);
    if (!res) return { ok: false, reason: "offline" };
    const status = res.response.status;
    if (status === 200) return { ok: true };
    const code = problemCode(res.error);
    if (status === 409) return { ok: false, reason: "taken" };
    if (status === 422) return { ok: false, reason: code === "pin_length" ? "length" : "unexpected" };
    if (status === 403) return { ok: false, reason: code === "reauth_required" ? "reauth" : "forbidden" };
    if (status >= 500) return { ok: false, reason: "server" };
    return { ok: false, reason: "unexpected" };
  }

  /** End the owner session on this tablet. Never fails the screen; one retry because a lost call leaves the cookie. */
  async signOut(): Promise<void> {
    if (!this.csrf) return;
    const out = () =>
      this.client.POST("/auth/logout", { headers: { "X-CSRF-Token": this.csrf } }).catch(() => null);
    const first = await out();
    if (!first || first.response.status >= 500) await out();
    this.csrf = "";
  }

  /**
   * A session cookie left on the tablet by an earlier owner screen that was closed or offline before it could sign
   * out (review m3): if the API still knows one, end it. Best effort.
   */
  async clearStale(): Promise<void> {
    if (this.csrf) return;
    const session = await this.client.GET("/auth/session").catch(() => null);
    const token = session?.data?.csrf_token;
    if (!session?.response.ok || typeof token !== "string") return;
    this.csrf = token;
    await this.signOut();
  }
}

// POST /v1/devices/pair (CORE-04): the one call a device makes before it has a token. Network code lives
// in src/lib/api (apps/pos/AGENTS.md); the screen gets a plain outcome and never sees HTTP.

import { type ApiClient, createApiClient, type Schemas } from "@pos/contracts";
import type { DeviceIdentity } from "../cashier/types";
import type { DevicePlatform } from "../device/platform";
import { parseRole } from "../roles/role";

export type PairFailure =
  | "invalid" // pairing_code_invalid
  | "expired" // pairing_code_expired
  | "used" // pairing_code_used
  | "limit" // device_limit
  | "too_many" // 429: 5 wrong codes in 10 minutes from this address
  | "offline"
  | "server"
  | "unexpected";

export type PairOutcome =
  | {
      ok: true;
      identity: DeviceIdentity;
      token: string /** Kiosk only: the hash of its exit PIN. */;
      exitPinHash?: string;
    }
  | { ok: false; reason: PairFailure /** Seconds, from Retry-After on a 429. */; retryAfter?: number };

export interface PairInput {
  code: string;
  name: string;
  platform: DevicePlatform;
  appVersion?: string;
}

export const CODE_LENGTH = 6;

/** A client for calls without a token. Pass `fetch` in tests. */
export function makePublicClient(baseUrl: string, fetchImpl?: typeof fetch): ApiClient {
  return createApiClient(baseUrl, fetchImpl ? { fetch: fetchImpl } : {});
}

const BY_CODE: Record<string, PairFailure> = {
  pairing_code_invalid: "invalid",
  pairing_code_expired: "expired",
  pairing_code_used: "used",
  device_limit: "limit",
};

const isText = (v: unknown): v is string => typeof v === "string" && v !== "";

/** Outlet code as the contract defines it (`PairResult.outlet_code`, pattern `^[A-Z]{2,5}$`). */
const OUTLET_CODE = /^[A-Z]{2,5}$/;

/** A `PairResult` (pair and enroll answer the same) as identity and token, or "unexpected" when it is not whole. */
export function readPairResult(d: Schemas["PairResult"] | undefined): PairOutcome {
  if (!d || !isText(d.device_token) || !isText(d.device_id) || !isText(d.device_code)) {
    return { ok: false, reason: "unexpected" };
  }
  if (!isText(d.business_id) || !isText(d.outlet_id)) return { ok: false, reason: "unexpected" };
  // The receipt number needs it and a made-up prefix would hide a broken server, so refuse the answer.
  if (!isText(d.outlet_code) || !OUTLET_CODE.test(d.outlet_code)) return { ok: false, reason: "unexpected" };
  return {
    ok: true,
    token: d.device_token,
    ...(d.role === "kiosk" && isText(d.exit_pin_hash) ? { exitPinHash: d.exit_pin_hash } : {}),
    identity: {
      business_id: d.business_id,
      outlet_id: d.outlet_id,
      device_id: d.device_id,
      outlet_code: d.outlet_code,
      device_code: d.device_code,
      // Only a role the server named is kept: an identity without one stays what it always was (a cashier).
      ...(isText(d.role) ? { role: parseRole(d.role) } : {}),
    },
  };
}

export async function pairDevice(client: ApiClient, input: PairInput): Promise<PairOutcome> {
  const res = await client
    .POST("/devices/pair", {
      body: {
        code: input.code,
        platform: input.platform,
        name: input.name,
        ...(input.appVersion ? { app_version: input.appVersion } : {}),
      },
    })
    .catch(() => null); // fetch throws when there is no network
  if (!res) return { ok: false, reason: "offline" };

  const status = res.response.status;
  if (status === 201 || status === 200) return readPairResult(res.data);
  if (status === 429) {
    const wait = Number(res.response.headers.get("Retry-After"));
    return { ok: false, reason: "too_many", ...(wait > 0 ? { retryAfter: wait } : {}) };
  }
  if (status === 422) {
    const code = (res.error as { code?: unknown } | undefined)?.code;
    return { ok: false, reason: (typeof code === "string" && BY_CODE[code]) || "unexpected" };
  }
  if (status >= 500) return { ok: false, reason: "server" };
  return { ok: false, reason: "unexpected" };
}

import type { ApiClient, Schemas } from "@pos/contracts";
import { type Fetched, guard, guardEmpty, type Result } from "../api/result.js";

export type Device = Schemas["Device"];
export type Outlet = Schemas["Outlet"];
/** What a tablet can be paired as (PKG-02, docs/specs/device-roles.md). The default is the till. */
export type PairableRole = "cashier" | "customer_display" | "queue_display" | "kiosk";
export const PAIRABLE_ROLES: readonly PairableRole[] = [
  "cashier",
  "customer_display",
  "queue_display",
  "kiosk",
];
export interface PairingCode {
  code: string;
  expires_at: string;
}

/** Device calls of the admin web (CORE-04). */
export class DevicesApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  outlets() {
    return guard(() => this.client.GET("/outlets", { params: { header: this.#header() } }));
  }

  list(outletId?: string) {
    return guard(() =>
      this.client.GET("/devices", {
        params: { header: this.#header(), query: outletId ? { outlet_id: outletId } : {} },
      }),
    );
  }

  /** The code is shown once; the server keeps only a hash. */
  createPairingCode(
    outletId: string,
    role: PairableRole = "cashier",
    exitPin?: string,
  ): Promise<Result<PairingCode>> {
    // The contract does not mark `code` and `expires_at` as required, but the server always sends them.
    return guard(
      () =>
        this.client.POST("/devices/pairing-codes", {
          params: { header: this.#header() },
          body: { outlet_id: outletId, role, ...(role === "kiosk" && exitPin ? { exit_pin: exitPin } : {}) },
        }) as Promise<Fetched<PairingCode>>,
    );
  }

  /** Revoking twice is fine: the server answers 204 both times. */
  revoke(deviceId: string): Promise<Result<null>> {
    return guardEmpty(() =>
      this.client.POST("/devices/{device_id}/revoke", {
        params: { header: this.#header(), path: { device_id: deviceId } },
      }),
    );
  }
}

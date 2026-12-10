import type { ApiClient } from "@pos/contracts";
import { guard } from "../api/result.js";
import type { ShiftsQuery } from "./summary.js";

/** Reads of the shift and cash screens (US-093, CORE-25/27). */
export class ShiftsApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  list(query: ShiftsQuery, cursor: string | null, limit = 50) {
    return guard(() =>
      this.client.GET("/shifts", {
        params: { header: this.#header(), query: { ...query, ...(cursor ? { cursor } : {}), limit } },
      }),
    );
  }

  get(id: string) {
    return guard(() =>
      this.client.GET("/shifts/{shift_id}", { params: { header: this.#header(), path: { shift_id: id } } }),
    );
  }

  devices() {
    return guard(() => this.client.GET("/devices", { params: { header: this.#header(), query: {} } }));
  }

  /** Names of the method codes; readable with report.view (`GET /payment-methods/names`), not only settings.manage. */
  paymentMethods() {
    return guard(() => this.client.GET("/payment-methods/names", { params: { header: this.#header() } }));
  }
}

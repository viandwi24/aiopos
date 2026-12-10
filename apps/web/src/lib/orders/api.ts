import type { ApiClient } from "@pos/contracts";
import { guard } from "../api/result.js";
import type { OrdersQuery } from "./filters.js";

/** Reads of the transactions screens (CORE-34). Writes (void, refund) live with their own feature. */
export class OrdersApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  list(query: OrdersQuery, cursor: string | null) {
    return guard(() =>
      this.client.GET("/orders", {
        params: { header: this.#header(), query: { ...query, ...(cursor ? { cursor } : {}), limit: 50 } },
      }),
    );
  }

  get(id: string) {
    return guard(() =>
      this.client.GET("/orders/{order_id}", { params: { header: this.#header(), path: { order_id: id } } }),
    );
  }

  devices() {
    return guard(() => this.client.GET("/devices", { params: { header: this.#header(), query: {} } }));
  }

  staff() {
    return guard(() => this.client.GET("/staff", { params: { header: this.#header() } }));
  }

  /** Names of the method codes; readable with report.view (`GET /payment-methods/names`), not only settings.manage. */
  paymentMethods() {
    return guard(() => this.client.GET("/payment-methods/names", { params: { header: this.#header() } }));
  }
}

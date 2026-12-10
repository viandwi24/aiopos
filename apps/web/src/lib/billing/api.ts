import type { ApiClient, Schemas } from "@pos/contracts";
import { guard } from "../api/result.js";

export type BillingOverview = Schemas["BillingOverview"];
export type BillingInvoice = Schemas["BillingInvoice"];
export type BillingModule = Schemas["BillingModule"];
export type BillingNotice = Schemas["BillingNotice"];

/** The Langganan calls (docs/specs/billing.md), on the typed client. Every call is the owner's (billing.manage). */
export class BillingApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  // The server keeps an answer under the Idempotency-Key, so a retry after a dropped connection is not a second change.
  #key() {
    return { "Idempotency-Key": crypto.randomUUID() };
  }

  overview() {
    return guard(() => this.client.GET("/billing", { params: { header: this.#header() } }));
  }

  startPlanTrial() {
    return guard(() =>
      this.client.POST("/billing/plan/trial", { params: { header: this.#header() }, headers: this.#key() }),
    );
  }

  checkoutPlan() {
    return guard(() =>
      this.client.POST("/billing/plan/checkout", {
        params: { header: this.#header() },
        headers: this.#key(),
      }),
    );
  }

  checkoutModule(key: string) {
    return guard(() =>
      this.client.POST("/billing/modules/{module_key}/checkout", {
        params: { header: this.#header(), path: { module_key: key } },
        headers: this.#key(),
      }),
    );
  }

  voidInvoice(id: string) {
    return guard(() =>
      this.client.POST("/billing/invoices/{invoice_id}/void", {
        params: { header: this.#header(), path: { invoice_id: id } },
        headers: this.#key(),
      }),
    );
  }

  /** The dev simulator "Tandai dibayar" (only with the mock provider). */
  simulatePay(id: string) {
    return guard(() =>
      this.client.POST("/billing/mock/simulate", {
        params: { header: this.#header() },
        body: { invoice_id: id },
        headers: this.#key(),
      }),
    );
  }
}

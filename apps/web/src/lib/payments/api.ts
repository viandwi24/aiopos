import type { ApiClient, Schemas } from "@pos/contracts";
import { guard } from "../api/result.js";
import { uuidv7 } from "../ids.js";

export type AdminIntent = Schemas["AdminPaymentIntent"];
export type OrphanPayment = Schemas["OrphanPayment"];
export type IntentStatus = AdminIntent["status"];

/** Calls of the QRIS screen (CORE-17, US-064): intents, orphan payments, settling one, the dev simulator. */
export class PaymentsApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  intents(status: IntentStatus | "", cursor: string | null, limit = 50) {
    return guard(() =>
      this.client.GET("/payments/intents", {
        params: {
          header: this.#header(),
          query: { ...(status ? { status } : {}), ...(cursor ? { cursor } : {}), limit },
        },
      }),
    );
  }

  orphans(resolved: boolean) {
    return guard(() =>
      this.client.GET("/payments/orphans", { params: { header: this.#header(), query: { resolved } } }),
    );
  }

  link(intentId: string, orderId: string, note: string) {
    const trimmed = note.trim();
    return guard(() =>
      this.client.POST("/payments/orphans/{intent_id}/link", {
        params: { header: { ...this.#header(), "Idempotency-Key": uuidv7() }, path: { intent_id: intentId } },
        body: trimmed === "" ? { order_id: orderId } : { order_id: orderId, note: trimmed },
      }),
    );
  }

  refundedOutside(intentId: string, note: string) {
    return guard(() =>
      this.client.POST("/payments/orphans/{intent_id}/refunded-outside", {
        params: { header: { ...this.#header(), "Idempotency-Key": uuidv7() }, path: { intent_id: intentId } },
        body: { note: note.trim() },
      }),
    );
  }

  simulate(intentId: string, outcome: "paid" | "failed") {
    return guard(() =>
      this.client.POST("/payments/mock/simulate", {
        params: { header: { ...this.#header(), "Idempotency-Key": uuidv7() } },
        body: { intent_id: intentId, outcome },
      }),
    );
  }
}

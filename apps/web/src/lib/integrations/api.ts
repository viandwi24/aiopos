import type { ApiClient, Schemas } from "@pos/contracts";
import { guard, type Result } from "../api/result.js";

export type ApiKey = Schemas["ApiKey"];
export type ApiKeyCreated = Schemas["ApiKeyCreated"];
export type Webhook = Schemas["WebhookEndpoint"];
export type WebhookCreated = Schemas["WebhookEndpointCreated"];
export type Delivery = Schemas["WebhookDelivery"];
export type DeliveryPage = Schemas["WebhookDeliveryPage"];
export type Options = Schemas["IntegrationOptions"];
export type NewKey = Schemas["CreateApiKeyRequest"];
export type NewWebhook = Schemas["CreateWebhookRequest"];

/**
 * Integration calls of the admin web (docs/specs/public-api.md). Owner only. Creating a key or an endpoint and
 * rotating a secret are sensitive (403 `reauth_required`), and their answers carry a secret: those calls have no
 * Idempotency-Key, the server never stores the answer.
 */
export class IntegrationsApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  options() {
    return guard(() => this.client.GET("/integrations/options", { params: { header: this.#header() } }));
  }

  async keys(): Promise<Result<ApiKey[]>> {
    const r = await guard(() =>
      this.client.GET("/integrations/api-keys", { params: { header: this.#header() } }),
    );
    return r.ok ? { ...r, data: r.data.items } : r;
  }

  createKey(body: NewKey) {
    return guard(() =>
      this.client.POST("/integrations/api-keys", { params: { header: this.#header() }, body }),
    );
  }

  revokeKey(keyId: string) {
    return guard(() =>
      this.client.POST("/integrations/api-keys/{key_id}/revoke", {
        params: { header: this.#header(), path: { key_id: keyId } },
      }),
    );
  }

  async webhooks(): Promise<Result<Webhook[]>> {
    const r = await guard(() =>
      this.client.GET("/integrations/webhooks", { params: { header: this.#header() } }),
    );
    return r.ok ? { ...r, data: r.data.items } : r;
  }

  createWebhook(body: NewWebhook) {
    return guard(() =>
      this.client.POST("/integrations/webhooks", { params: { header: this.#header() }, body }),
    );
  }

  setWebhookStatus(id: string, status: "active" | "disabled") {
    return guard(() =>
      this.client.PATCH("/integrations/webhooks/{webhook_id}", {
        params: { header: this.#header(), path: { webhook_id: id } },
        body: { status },
      }),
    );
  }

  rotateSecret(id: string) {
    return guard(() =>
      this.client.POST("/integrations/webhooks/{webhook_id}/rotate-secret", {
        params: { header: this.#header(), path: { webhook_id: id } },
      }),
    );
  }

  test(id: string) {
    return guard(() =>
      this.client.POST("/integrations/webhooks/{webhook_id}/test", {
        params: { header: this.#header(), path: { webhook_id: id } },
      }),
    );
  }

  deliveries(id: string, cursor?: string) {
    return guard(() =>
      this.client.GET("/integrations/webhooks/{webhook_id}/deliveries", {
        params: {
          header: this.#header(),
          path: { webhook_id: id },
          query: { limit: 20, ...(cursor ? { cursor } : {}) },
        },
      }),
    );
  }

  resend(deliveryId: string) {
    return guard(() =>
      this.client.POST("/integrations/webhook-deliveries/{delivery_id}/resend", {
        params: { header: this.#header(), path: { delivery_id: deliveryId } },
      }),
    );
  }
}

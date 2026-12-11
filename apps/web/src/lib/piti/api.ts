import type { ApiClient, Schemas } from "@pos/contracts";
import { guard } from "../api/result.js";

export type Merchant = Schemas["PitiMerchant"];
export type MerchantCreate = Schemas["PitiMerchantCreate"];
export type Verification = Schemas["PitiVerification"];
export type VerificationInput = Schemas["PitiVerificationInput"];
export type Agreement = Schemas["PitiAgreement"];
export type OwnAccount = Schemas["PitiOwnAccount"];
export type RoutesView = Schemas["PaymentRoutes"];
export type ProviderInfo = Schemas["PaymentProviderInfo"];
export type PaymentRoute = Schemas["PaymentRoute"];
export type ProviderRefund = Schemas["ProviderRefund"];

export interface PayoutInput {
  bank: string;
  account_number: string;
  holder_name: string;
}

/**
 * Calls of "Pembayaran digital" (CORE-38, owner only: `settings.manage`): sub-merchant onboarding at Piti, the QRIS
 * route and the own-keys module. Bank account numbers, the NIK and keys only travel in a request body: nothing here
 * keeps them. Saving or removing own keys is sensitive (403 `reauth_required`).
 */
export class PitiApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  merchant() {
    return guard(() => this.client.GET("/payments/piti/merchant", { params: { header: this.#header() } }));
  }

  register(body: MerchantCreate) {
    return guard(() =>
      this.client.POST("/payments/piti/merchant", { params: { header: this.#header() }, body }),
    );
  }

  refresh() {
    return guard(() =>
      this.client.POST("/payments/piti/merchant/refresh", { params: { header: this.#header() } }),
    );
  }

  verification() {
    return guard(() =>
      this.client.GET("/payments/piti/merchant/verification", { params: { header: this.#header() } }),
    );
  }

  saveVerification(body: VerificationInput) {
    return guard(() =>
      this.client.PATCH("/payments/piti/merchant/verification", { params: { header: this.#header() }, body }),
    );
  }

  uploadDocument(kind: string, file: File) {
    return guard(() =>
      this.client.POST("/payments/piti/merchant/documents", {
        params: { header: this.#header() },
        body: { kind, file: "" },
        bodySerializer: () => {
          const form = new FormData();
          form.append("kind", kind);
          form.append("file", file, file.name);
          return form;
        },
      }),
    );
  }

  savePayout(body: PayoutInput) {
    return guard(() =>
      this.client.PUT("/payments/piti/merchant/payout-account", { params: { header: this.#header() }, body }),
    );
  }

  submit() {
    return guard(() =>
      this.client.POST("/payments/piti/merchant/submit", { params: { header: this.#header() } }),
    );
  }

  agreementLink() {
    return guard(() =>
      this.client.POST("/payments/piti/merchant/agreement-link", { params: { header: this.#header() } }),
    );
  }

  routes() {
    return guard(() => this.client.GET("/payments/routes", { params: { header: this.#header() } }));
  }

  /** Sets only the primary; the fallback of the route is kept as it is (it has its own screen). */
  setRoute(
    method: string,
    primary: string,
    fallback: string | null,
    fallbackOn: PaymentRoute["fallback_on"],
  ) {
    return guard(() =>
      this.client.PUT("/payments/routes/{method_code}", {
        params: { header: this.#header(), path: { method_code: method } },
        body: {
          primary: primary || null,
          fallback: primary && fallback && fallback !== primary ? fallback : null,
          fallback_on: fallbackOn,
        },
      }),
    );
  }

  own() {
    return guard(() => this.client.GET("/payments/piti/own", { params: { header: this.#header() } }));
  }

  prepareOwn() {
    return guard(() => this.client.POST("/payments/piti/own", { params: { header: this.#header() } }));
  }

  saveKeys(apiKey: string, webhookSecret: string) {
    return guard(() =>
      this.client.PUT("/payments/piti/own/keys", {
        params: { header: this.#header() },
        body: { api_key: apiKey, ...(webhookSecret !== "" ? { webhook_secret: webhookSecret } : {}) },
      }),
    );
  }

  testOwn() {
    return guard(() => this.client.POST("/payments/piti/own/test", { params: { header: this.#header() } }));
  }

  removeOwn() {
    return guard(() => this.client.DELETE("/payments/piti/own", { params: { header: this.#header() } }));
  }

  /** Refunds of the QRIS part of a cashier refund (`needs_attention` is the count for the badge, whatever the filter). */
  refunds(status?: ProviderRefund["status"]) {
    return guard(() =>
      this.client.GET("/payments/provider-refunds", {
        params: { header: this.#header(), ...(status ? { query: { status } } : {}) },
      }),
    );
  }

  retryRefund(id: string) {
    return guard(() =>
      this.client.POST("/payments/provider-refunds/{id}/retry", {
        params: { header: this.#header(), path: { id } },
      }),
    );
  }
}

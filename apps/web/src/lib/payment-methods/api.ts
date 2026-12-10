import type { ApiClient, Schemas } from "@pos/contracts";
import { guard, type Result } from "../api/result.js";
import type { PaymentMethod } from "./rules.js";

export type MdrRate = Schemas["MdrRate"];
export type MdrRateInput = Schemas["MdrRateInput"];

/** Payment method calls (CORE-18, `settings.manage`). The server makes the code from the name. */
export class PaymentMethodsApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  async list(): Promise<Result<PaymentMethod[]>> {
    const r = await guard(() => this.client.GET("/payment-methods", { params: { header: this.#header() } }));
    return r.ok ? { ok: true, data: r.data.items, etag: r.etag } : r;
  }

  create(name: string): Promise<Result<PaymentMethod>> {
    return guard(() =>
      this.client.POST("/payment-methods", { params: { header: this.#header() }, body: { name } }),
    );
  }

  setEnabled(code: string, enabled: boolean): Promise<Result<PaymentMethod>> {
    return guard(() =>
      this.client.PATCH("/payment-methods/{method_code}", {
        params: { header: this.#header(), path: { method_code: code } },
        body: { enabled },
      }),
    );
  }

  async reorder(codes: string[]): Promise<Result<PaymentMethod[]>> {
    const r = await guard(() =>
      this.client.PUT("/payment-methods/order", { params: { header: this.#header() }, body: { codes } }),
    );
    return r.ok ? { ok: true, data: r.data.items, etag: r.etag } : r;
  }

  /** The owner's MDR table (PAR-23): every row ever typed. `report.view` reads, `settings.manage` adds. */
  async mdr(): Promise<Result<MdrRate[]>> {
    const r = await guard(() => this.client.GET("/payment-mdr", { params: { header: this.#header() } }));
    return r.ok ? { ok: true, data: r.data.items, etag: r.etag } : r;
  }

  /** Append-only: a new rate is a new row from a later date. The client id makes a retry safe. */
  addMdr(body: MdrRateInput): Promise<Result<MdrRate>> {
    return guard(() => this.client.POST("/payment-mdr", { params: { header: this.#header() }, body }));
  }
}

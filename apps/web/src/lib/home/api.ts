import type { ApiClient, Schemas } from "@pos/contracts";
import { guard, type Result } from "../api/result.js";

export type SalesSummary = Schemas["SalesSummary"];

/** The reads of the "Hari ini" home: the sales summary of a day range (CORE-31/32, `report.view`). */
export class HomeApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  /** `from` and `to` are business-local days, both counted. */
  salesSummary(
    from: string,
    to: string,
    outletId?: string,
    basis?: "accrual" | "cash",
  ): Promise<Result<SalesSummary>> {
    return guard(() =>
      this.client.GET("/reports/sales-summary", {
        params: {
          header: this.#header(),
          query: {
            from,
            to,
            ...(outletId ? { outlet_id: outletId } : {}),
            ...(basis === "cash" ? { basis } : {}),
          },
        },
      }),
    );
  }

  /** True when the business has at least one product (archived ones do not count). */
  async hasProducts(): Promise<Result<boolean>> {
    const result = await guard(() =>
      this.client.GET("/products", { params: { header: this.#header(), query: {} } }),
    );
    if (!result.ok) return result;
    return { ok: true, data: (result.data.items ?? []).length > 0, etag: null };
  }

  async staffCount(): Promise<Result<number>> {
    const result = await guard(() => this.client.GET("/staff", { params: { header: this.#header() } }));
    if (!result.ok) return result;
    const items = (result.data as { items?: { status?: string }[] }).items ?? [];
    return { ok: true, data: items.filter((p) => p.status !== "disabled").length, etag: null };
  }
}

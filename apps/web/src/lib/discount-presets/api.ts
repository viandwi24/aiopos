import type { ApiClient } from "@pos/contracts";
import { guard, type Result } from "../api/result.js";
import type { DiscountKind, DiscountPreset, DiscountScope } from "./rules.js";

export interface PresetInput {
  name: string;
  kind: DiscountKind;
  value: number;
  scope: DiscountScope;
}

/** Ready-made discount calls (PAR-02, `discount.manage`). */
export class DiscountPresetsApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  async list(): Promise<Result<DiscountPreset[]>> {
    const r = await guard(() => this.client.GET("/discount-presets", { params: { header: this.#header() } }));
    return r.ok ? { ok: true, data: r.data.items, etag: r.etag } : r;
  }

  create(input: PresetInput): Promise<Result<DiscountPreset>> {
    return guard(() =>
      this.client.POST("/discount-presets", { params: { header: this.#header() }, body: input }),
    );
  }

  update(id: string, patch: Partial<PresetInput> & { enabled?: boolean }): Promise<Result<DiscountPreset>> {
    return guard(() =>
      this.client.PATCH("/discount-presets/{preset_id}", {
        params: { header: this.#header(), path: { preset_id: id } },
        body: patch,
      }),
    );
  }

  archive(id: string): Promise<Result<DiscountPreset>> {
    return guard(() =>
      this.client.POST("/discount-presets/{preset_id}/archive", {
        params: { header: this.#header(), path: { preset_id: id } },
      }),
    );
  }

  async reorder(ids: string[]): Promise<Result<DiscountPreset[]>> {
    const r = await guard(() =>
      this.client.PUT("/discount-presets/order", { params: { header: this.#header() }, body: { ids } }),
    );
    return r.ok ? { ok: true, data: r.data.items, etag: r.etag } : r;
  }
}

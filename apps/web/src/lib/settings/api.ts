import type { ApiClient, Schemas } from "@pos/contracts";
import { guard, type Result } from "../api/result.js";
import type { Settings, SettingsPatch } from "./form.js";

export type Outlet = Schemas["Outlet"];
export type Preset = Schemas["Preset"];

export interface NewOutlet {
  id: string;
  name: string;
  code: string;
  address?: string;
  phone?: string;
}

/** Business settings, preset and outlets of the admin web (openapi tags settings, businesses, devices). */
export class SettingsApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  get(): Promise<Result<Settings>> {
    return guard(() => this.client.GET("/settings", { params: { header: this.#header() } }));
  }

  /** Sensitive: 403 `reauth_required` when the password was typed over 15 minutes ago. */
  update(patch: SettingsPatch): Promise<Result<Settings>> {
    return guard(() => this.client.PATCH("/settings", { params: { header: this.#header() }, body: patch }));
  }

  setPreset(preset: Preset): Promise<Result<{ preset: Preset }>> {
    return guard(() =>
      this.client.PUT("/settings/preset", { params: { header: this.#header() }, body: { preset } }),
    );
  }

  outlets(): Promise<Result<Outlet[]>> {
    return guard(() => this.client.GET("/outlets", { params: { header: this.#header() } })).then((r) =>
      r.ok ? { ok: true, data: r.data.items, etag: r.etag } : r,
    );
  }

  /** Phone and address of an outlet (PAR-19 "Profil toko"); empty text clears the value. */
  updateOutlet(
    id: string,
    patch: { name?: string; address?: string; phone?: string },
  ): Promise<Result<Outlet>> {
    return guard(() =>
      this.client.PATCH("/outlets/{outlet_id}", {
        params: { header: this.#header(), path: { outlet_id: id } },
        body: patch,
      }),
    );
  }

  /** The id doubles as the Idempotency-Key, so a retry after a dropped answer is not a second outlet. */
  createOutlet(outlet: NewOutlet): Promise<Result<Outlet>> {
    return guard(() =>
      this.client.POST("/outlets", {
        params: { header: { ...this.#header(), "Idempotency-Key": outlet.id } },
        body: outlet,
      }),
    );
  }
}

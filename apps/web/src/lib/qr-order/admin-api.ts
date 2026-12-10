import type { ApiClient, Schemas } from "@pos/contracts";
import { messages } from "#lib";
import { problemSentence } from "../api/problem.js";
import { guard } from "../api/result.js";
import type { ApiProblem } from "../catalog/errors.js";

export type QrTable = Schemas["FnbQrTable"];
export type QrOverview = Schemas["FnbQrOverview"];
export type QrSettingsPatch = Schemas["FnbQrSettingsInput"];

/** Calls of the module fnb.qr_order for the admin: the QR of each table, the switch, a new token. */
export class QrOrderApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  overview(outletId: string) {
    return guard(() =>
      this.client.GET("/fnb/qr", { params: { header: this.#header(), query: { outlet_id: outletId } } }),
    );
  }

  setAccepting(accepting: boolean) {
    return guard(() =>
      this.client.PUT("/fnb/qr/settings", { params: { header: this.#header() }, body: { accepting } }),
    );
  }

  /** Only the fields in `patch` change (masa aktif, bayar nanti atau sekarang, menu per kategori). */
  updateSettings(patch: QrSettingsPatch) {
    return guard(() =>
      this.client.PUT("/fnb/qr/settings", { params: { header: this.#header() }, body: patch }),
    );
  }

  /** The "Habis" switch of a product on the QR menu. */
  setAvailable(productId: string, available: boolean) {
    return guard(() =>
      this.client.PUT("/fnb/qr/products/{product_id}", {
        params: { header: this.#header(), path: { product_id: productId } },
        body: { available },
      }),
    );
  }

  rotate(tableId: string) {
    return guard(() =>
      this.client.POST("/fnb/qr/tables/{table_id}/rotate", {
        params: { header: this.#header(), path: { table_id: tableId } },
      }),
    );
  }
}

/** One Indonesian sentence for a refused call. */
export function qrProblemText(problem: ApiProblem): string {
  return problemSentence(
    problem,
    { ...messages.qrOrder.admin.errors },
    { forbidden: messages.qrOrder.admin.errors.forbidden },
  );
}

import type { ApiClient, Schemas } from "@pos/contracts";
import { messages } from "#lib";
import { problemSentence } from "../api/problem.js";
import { guard } from "../api/result.js";
import type { ApiProblem } from "../catalog/errors.js";

export type UnitsVariant = Schemas["UnitsVariant"];
export type UnitsVariantInput = Schemas["UnitsVariantInput"];
export type UnitsSummary = Schemas["UnitsVariantSummary"];

/** Calls of the module retail.units. Unit ids are made by the caller (UUIDv7). */
export class UnitsApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  list() {
    return guard(() => this.client.GET("/units/variants", { params: { header: this.#header() } }));
  }

  get(variantId: string) {
    return guard(() =>
      this.client.GET("/units/variants/{variant_id}", {
        params: { header: this.#header(), path: { variant_id: variantId } },
      }),
    );
  }

  save(variantId: string, body: UnitsVariantInput) {
    return guard(() =>
      this.client.PUT("/units/variants/{variant_id}", {
        params: { header: this.#header(), path: { variant_id: variantId } },
        body,
      }),
    );
  }

  remove(variantId: string) {
    return guard(() =>
      this.client.DELETE("/units/variants/{variant_id}", {
        params: { header: this.#header(), path: { variant_id: variantId } },
      }),
    );
  }
}

export function unitsProblemText(problem: ApiProblem): string {
  return problemSentence(
    problem,
    { ...messages.units.errors },
    { forbidden: messages.units.errors.forbidden },
  );
}

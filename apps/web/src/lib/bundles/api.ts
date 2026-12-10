import type { ApiClient, Schemas } from "@pos/contracts";
import { messages } from "#lib";
import { problemSentence } from "../api/problem.js";
import { guard } from "../api/result.js";
import type { ApiProblem } from "../catalog/errors.js";

export type Bundle = Schemas["BundlesBundle"];
export type BundleInput = Schemas["BundlesBundleInput"];

/** Calls of the module retail.bundles. */
export class BundlesApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  list() {
    return guard(() => this.client.GET("/bundles", { params: { header: this.#header() } }));
  }

  get(productId: string) {
    return guard(() =>
      this.client.GET("/bundles/{product_id}", {
        params: { header: this.#header(), path: { product_id: productId } },
      }),
    );
  }

  save(productId: string, body: BundleInput) {
    return guard(() =>
      this.client.PUT("/bundles/{product_id}", {
        params: { header: this.#header(), path: { product_id: productId } },
        body,
      }),
    );
  }

  remove(productId: string) {
    return guard(() =>
      this.client.DELETE("/bundles/{product_id}", {
        params: { header: this.#header(), path: { product_id: productId } },
      }),
    );
  }
}

export function bundlesProblemText(problem: ApiProblem): string {
  return problemSentence(
    problem,
    { ...messages.bundles.errors },
    { forbidden: messages.bundles.errors.forbidden },
  );
}

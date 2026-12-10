import type { ApiClient } from "@pos/contracts";
import { guard } from "../api/result.js";
import type { CreateGroup, CreateOption, UpdateGroup, UpdateOption } from "./form.js";

/** Option group calls of the admin web (CORE-09). Ids are made in the browser and double as the Idempotency-Key. */
export class ModifiersApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  list(includeArchived = false) {
    return guard(() =>
      this.client.GET("/modifier-groups", {
        params: { header: this.#header(), query: includeArchived ? { include_archived: true } : {} },
      }),
    );
  }

  create(body: CreateGroup) {
    return guard(() =>
      this.client.POST("/modifier-groups", {
        params: { header: { ...this.#header(), "Idempotency-Key": body.id } },
        body,
      }),
    );
  }

  update(id: string, body: UpdateGroup) {
    return guard(() =>
      this.client.PATCH("/modifier-groups/{group_id}", {
        params: { header: this.#header(), path: { group_id: id } },
        body,
      }),
    );
  }

  addOption(groupId: string, body: CreateOption) {
    return guard(() =>
      this.client.POST("/modifier-groups/{group_id}/options", {
        params: { header: { ...this.#header(), "Idempotency-Key": body.id }, path: { group_id: groupId } },
        body,
      }),
    );
  }

  updateOption(groupId: string, optionId: string, body: UpdateOption) {
    return guard(() =>
      this.client.PATCH("/modifier-groups/{group_id}/options/{option_id}", {
        params: { header: this.#header(), path: { group_id: groupId, option_id: optionId } },
        body,
      }),
    );
  }

  /** A fresh read gives the product's ETag for the `If-Match` of the change below. */
  product(id: string) {
    return guard(() =>
      this.client.GET("/products/{product_id}", {
        params: { header: this.#header(), path: { product_id: id } },
      }),
    );
  }

  setProductGroups(productId: string, groupIds: string[], etag: string | null) {
    return guard(() =>
      this.client.PUT("/products/{product_id}/modifier-groups", {
        params: {
          header: { ...this.#header(), ...(etag ? { "If-Match": etag } : {}) },
          path: { product_id: productId },
        },
        body: { group_ids: groupIds },
      }),
    );
  }
}

import type { ApiClient, Schemas } from "@pos/contracts";
import { guard } from "../api/result.js";
import { uuidv7 } from "../ids.js";

export type SyncReview = Schemas["SyncReview"];
export type SyncReviewSummary = Schemas["SyncReviewSummary"];

export interface ReviewQuery {
  status?: "open" | "resolved";
  result?: "rejected" | "needs_review";
  code?: string;
  outlet_id?: string;
  device_id?: string;
  from?: string;
  to?: string;
}

/** Calls of "Perlu ditinjau" (US-143): the list across every tablet, and marking one handled. */
export class SyncReviewApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  list(query: ReviewQuery, cursor: string | null, limit = 50) {
    return guard(() =>
      this.client.GET("/sync/reviews", {
        params: { header: this.#header(), query: { ...query, ...(cursor ? { cursor } : {}), limit } },
      }),
    );
  }

  /** Resolving twice answers the first resolution, so a fresh key per click is safe. */
  resolve(mutationId: string, note: string) {
    const trimmed = note.trim();
    return guard(() =>
      this.client.POST("/sync/reviews/{mutation_id}/resolve", {
        params: {
          header: { ...this.#header(), "Idempotency-Key": uuidv7() },
          path: { mutation_id: mutationId },
        },
        body: trimmed === "" ? {} : { note: trimmed },
      }),
    );
  }
}

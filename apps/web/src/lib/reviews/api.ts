import type { ApiClient, Schemas } from "@pos/contracts";
import { messages } from "#lib";
import { problemSentence } from "../api/problem.js";
import { guard, guardEmpty, type Result } from "../api/result.js";
import type { ApiProblem } from "../catalog/errors.js";

export type ReviewList = Schemas["ReviewList"];
export type Review = Schemas["Review"];

export const MAX_COMMENT = 500;
export const MAX_NICKNAME = 40;
export const PAGE_SIZE = 20;

export interface ReviewQuery {
  rating?: number;
  include_hidden?: boolean;
  offset?: number;
  limit?: number;
}

/** The owner's side of receipt reviews (PAR-10): read with report.view, hide with review.manage, switch with settings.manage. */
export class ReviewsApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  list(query: ReviewQuery = {}): Promise<Result<ReviewList>> {
    return guard(() =>
      this.client.GET("/reviews", {
        params: { header: this.#header(), query: { limit: PAGE_SIZE, ...query } },
      }),
    );
  }

  hide(id: string, reason: string): Promise<Result<null>> {
    return guardEmpty(() =>
      this.client.POST("/reviews/{review_id}/hide", {
        params: { header: this.#header(), path: { review_id: id } },
        body: { reason },
      }),
    );
  }

  setEnabled(enabled: boolean): Promise<Result<{ enabled: boolean }>> {
    return guard(() =>
      this.client.PUT("/reviews/settings", { params: { header: this.#header() }, body: { enabled } }),
    );
  }
}

/** One sentence for a refused owner-side call. */
export function reviewsProblemText(problem: ApiProblem): string {
  return problemSentence(problem, messages.reviews.hide.errors);
}

export type SubmitResult = { ok: true } | { ok: false; message: string; already: boolean };

/** The buyer's call from the public receipt page. Never throws: a dropped connection is a message. */
export async function submitReview(
  client: ApiClient,
  token: string,
  body: { rating: number; comment: string; nickname: string },
): Promise<SubmitResult> {
  const e = messages.reviews.buyer.errors;
  try {
    const { response, error } = await client.POST("/public/receipts/{token}/review", {
      params: { path: { token } },
      body: {
        rating: body.rating,
        ...(body.comment.trim() ? { comment: body.comment.trim() } : {}),
        ...(body.nickname.trim() ? { nickname: body.nickname.trim() } : {}),
      },
    });
    if (response.ok) return { ok: true };
    const code = String((error as { code?: unknown } | undefined)?.code ?? "");
    if (code === "review_exists") return { ok: false, message: e.review_exists, already: true };
    if (response.status === 429) return { ok: false, message: e.rate_limited, already: false };
    const known = e as Record<string, string>;
    return { ok: false, message: known[code] ?? e.unknown, already: false };
  } catch {
    return { ok: false, message: e.network, already: false };
  }
}

/** Bar widths of the star distribution, 0 to 100 (display only; the counts come from the server). */
export function barPercents(distribution: readonly number[]): number[] {
  const top = Math.max(0, ...distribution);
  return distribution.map((n) => (top === 0 ? 0 : Math.round((n / top) * 100)));
}

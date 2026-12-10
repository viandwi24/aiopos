import { describe, expect, test } from "bun:test";
import type { ApiClient } from "@pos/contracts";
import { barPercents, submitReview } from "./api.js";

function clientAnswering(status: number, body: unknown): { client: ApiClient; sent: unknown[] } {
  const sent: unknown[] = [];
  const client = {
    POST: async (_path: string, init: { body: unknown }) => {
      sent.push(init.body);
      return { response: new Response(null, { status }), error: status >= 400 ? body : undefined };
    },
  } as unknown as ApiClient;
  return { client, sent };
}

describe("receipt review (buyer side)", () => {
  test("sends only rating, remark and nickname, leaving out empty ones", async () => {
    const { client, sent } = clientAnswering(201, {});
    expect(await submitReview(client, "t", { rating: 5, comment: "  ", nickname: "" })).toEqual({ ok: true });
    expect(sent).toEqual([{ rating: 5 }]);
    await submitReview(client, "t", { rating: 3, comment: " enak ", nickname: " Budi " });
    expect(sent[1]).toEqual({ rating: 3, comment: "enak", nickname: "Budi" });
  });

  test("a second review is 'already', other refusals get a sentence", async () => {
    const dup = await submitReview(clientAnswering(409, { code: "review_exists" }).client, "t", {
      rating: 4,
      comment: "",
      nickname: "",
    });
    expect(dup).toMatchObject({ ok: false, already: true });
    const limited = await submitReview(clientAnswering(429, { code: "rate_limited" }).client, "t", {
      rating: 4,
      comment: "",
      nickname: "",
    });
    expect(limited).toMatchObject({ ok: false, already: false });
    const expired = await submitReview(clientAnswering(404, { code: "receipt_expired" }).client, "t", {
      rating: 4,
      comment: "",
      nickname: "",
    });
    expect(expired.ok === false && expired.message).toContain("kedaluwarsa");
  });

  test("a dropped connection is a message, not an exception", async () => {
    const client = { POST: async () => Promise.reject(new Error("offline")) } as unknown as ApiClient;
    const r = await submitReview(client, "t", { rating: 4, comment: "", nickname: "" });
    expect(r.ok).toBe(false);
  });
});

describe("star bars", () => {
  test("scale to the largest count; no reviews is all zero", () => {
    expect(barPercents([1, 0, 0, 2, 4])).toEqual([25, 0, 0, 50, 100]);
    expect(barPercents([0, 0, 0, 0, 0])).toEqual([0, 0, 0, 0, 0]);
  });
});

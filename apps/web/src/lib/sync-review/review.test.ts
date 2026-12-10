import { describe, expect, test } from "bun:test";
import type { SyncReview } from "./api.js";
import {
  codeText,
  defaultReviewFilter,
  headline,
  isReviewFiltered,
  KNOWN_CODES,
  reviewLinks,
  reviewQuery,
  summaryLines,
} from "./review.js";

function item(over: Partial<SyncReview> = {}): SyncReview {
  return {
    mutation_id: "m1",
    type: "order.complete",
    result: "needs_review",
    code: "total_mismatch",
    held: false,
    device_id: "d1",
    device_code: "K1",
    device_name: "Tablet",
    outlet_id: "o1",
    device_seq: 42,
    received_at: "2026-12-09T03:00:00Z",
    actor_name: "Budi",
    summary: {
      order_id: "ord1",
      order_number: "K1-0007",
      total: 25000,
      paid: 30000,
      lines: 2,
      shift_id: "sh1",
    },
    status: "open",
    resolved_at: null,
    resolved_by: null,
    resolver_name: "",
    note: "",
    ...over,
  };
}

describe("sync review", () => {
  test("the default filter shows open items and sends only status", () => {
    const f = defaultReviewFilter();
    expect(isReviewFiltered(f)).toBe(false);
    expect(reviewQuery(f)).toEqual({ ok: true, query: { status: "open" } });
    expect(
      reviewQuery({ ...f, status: "all", result: "rejected", from: "2026-12-01", to: "2026-12-09" }),
    ).toEqual({
      ok: true,
      query: { result: "rejected", from: "2026-12-01", to: "2026-12-09" },
    });
    expect(reviewQuery({ ...f, from: "2026-12-09", to: "2026-12-01" }).ok).toBe(false);
  });

  test("every code the specs list has a sentence; unknown codes stay readable", () => {
    for (const code of [
      "total_mismatch",
      "double_payment",
      "payment_over",
      "method_disabled",
      "discount_unapproved",
      "approver_changed",
      "actor_permission",
      "open_bill_changed",
      "device_revoked",
      "unsupported_type",
      "shift_conflict",
    ])
      expect(KNOWN_CODES).toContain(code);
    expect(codeText("total_mismatch")).toContain("server");
    expect(codeText("brand_new_code")).toContain("brand_new_code");
  });

  test("summary lines use rupiah from the server and name the cashier", () => {
    const lines = summaryLines(item(), "Asia/Jakarta");
    expect(lines[0]).toBe("Kasir: Budi");
    expect(lines.some((l) => l.includes("25.000"))).toBe(true);
    expect(lines.at(-1)).toBe("Urutan tablet #42");
    expect(summaryLines(item({ summary: null, actor_name: "" }), "Asia/Jakarta")).toHaveLength(1);
    expect(headline(item())).toBe("Penjualan · Struk K1-0007");
  });

  test("payment method codes are shown by the business's own names", () => {
    const withMethods = item({ summary: { methods: ["card", "cash"] } as SyncReview["summary"] });
    expect(
      summaryLines(withMethods, "Asia/Jakarta", [
        { code: "card", name: "Kartu (EDC)", kind: "manual", enabled: true },
      ]),
    ).toContain("Metode: Kartu (EDC), Tunai");
  });

  test("links: a flagged sale opens its transaction, a refused one does not; held goes to devices", () => {
    expect(reviewLinks(item()).map((l) => l.href)).toEqual(["/admin/transaksi/ord1", "/admin/shift/sh1"]);
    expect(reviewLinks(item({ result: "rejected" })).map((l) => l.href)).toEqual(["/admin/shift/sh1"]);
    expect(reviewLinks(item({ held: true })).map((l) => l.href)[0]).toBe("/admin/perangkat");
    expect(reviewLinks(item({ result: "rejected", type: "refund.create" })).map((l) => l.href)[0]).toBe(
      "/admin/transaksi/ord1",
    );
  });
});

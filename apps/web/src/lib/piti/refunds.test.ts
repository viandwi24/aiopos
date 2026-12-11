import { describe, expect, test } from "bun:test";
import type { ProviderRefund } from "./api.js";
import { badgeText, canRetry, refundReason, refundTone, shortRef, sortRefunds } from "./refunds.js";
import { notReadyProviders, primaryNotReady } from "./rules.js";

const row = (id: string, status: ProviderRefund["status"]) => ({ id, status }) as ProviderRefund;

describe("refunds", () => {
  test("only needs_attention rows can be retried", () => {
    expect(canRetry({ status: "needs_attention" })).toBe(true);
    for (const s of ["queued", "pending", "succeeded", "failed", "retried"] as const)
      expect(canRetry({ status: s })).toBe(false);
  });

  test("tones and reason fallback", () => {
    expect(refundTone("succeeded")).toBe("success");
    expect(refundTone("needs_attention")).toBe("destructive");
    expect(refundTone("pending")).toBe("info");
    expect(refundReason({ last_error: null })).toBe("Tidak ada keterangan.");
    expect(refundReason({ last_error: "  Saldo kurang " })).toBe("Saldo kurang");
  });

  test("badge hides zero and caps at 99+", () => {
    expect(badgeText(0)).toBeNull();
    expect(badgeText(-1)).toBeNull();
    expect(badgeText(3)).toBe("3");
    expect(badgeText(100)).toBe("99+");
  });

  test("needs_attention first, otherwise the server order", () => {
    const sorted = sortRefunds([row("a", "succeeded"), row("b", "needs_attention"), row("c", "pending")]);
    expect(sorted.map((r) => r.id)).toEqual(["b", "a", "c"]);
  });

  test("short ref is the last eight characters", () => {
    expect(shortRef("11111111-0000-4000-8000-000000000001")).toBe("00000001");
  });
});

describe("route readiness", () => {
  const providers = [
    { code: "mock", qris: true, account_bound: false, account_ready: true },
    { code: "piti_own", qris: true, account_bound: true, account_ready: false },
  ] as never[];
  test("lists account-bound providers without an active account", () => {
    expect(notReadyProviders(providers).map((p) => p.code)).toEqual(["piti_own"]);
    expect(primaryNotReady(providers, "piti_own")).toBe(true);
    expect(primaryNotReady(providers, "mock")).toBe(false);
    expect(primaryNotReady(providers, null)).toBe(false);
  });
});

import { describe, expect, test } from "bun:test";
import { canResend, labelList, lastResult, parseLimit, webhookState } from "./summary.js";

describe("integrations summary", () => {
  test("labels fall back to the key", () => {
    const options = [{ key: "orders.read", label: "Transaksi" }];
    expect(labelList(options, ["orders.read", "x.read"])).toBe("Transaksi, x.read");
  });

  test("an endpoint switched off by the server says so", () => {
    expect(webhookState({ status: "active", disabled_reason: null }).variant).toBe("success");
    expect(webhookState({ status: "disabled", disabled_reason: "auto_failures" }).variant).toBe("warning");
    expect(webhookState({ status: "disabled", disabled_reason: "manual" }).variant).toBe("secondary");
  });

  test("the last result is the status or the reason", () => {
    expect(lastResult({ status: "failed", last_status_code: 500, last_error: "http_500" })).toBe("HTTP 500");
    expect(lastResult({ status: "dead", last_status_code: null, last_error: "timeout" })).toContain(
      "tepat waktu",
    );
    expect(lastResult({ status: "dead", last_status_code: null, last_error: "aneh" })).toBe("aneh");
    expect(lastResult({ status: "pending", last_status_code: null, last_error: null })).toBe("");
  });

  test("only a pending delivery cannot be resent", () => {
    expect(canResend({ status: "pending" })).toBe(false);
    for (const s of ["delivered", "failed", "dead"] as const) expect(canResend({ status: s })).toBe(true);
  });

  test("the rate limit is empty or a whole number from 10 to 1200", () => {
    expect(parseLimit("")).toEqual({ ok: true, value: undefined });
    expect(parseLimit(" 250 ")).toEqual({ ok: true, value: 250 });
    for (const bad of ["9", "1201", "1.5", "-3", "abc", "1e3"]) expect(parseLimit(bad).ok).toBe(false);
  });
});

import { describe, expect, test } from "bun:test";
import { createToaster, type ToastApi, type ToastKind } from "./toast-queue";

function api(log: string[]): ToastApi {
  return {
    success: (m) => log.push(`success:${m}`),
    error: (m) => log.push(`error:${m}`),
    message: (m) => log.push(`message:${m}`),
  };
}
const tick = () => new Promise((r) => setTimeout(r, 0));

describe("toaster loading", () => {
  test("toasts fired before the toaster loads show in order once it has", async () => {
    const log: string[] = [];
    const t = createToaster(
      async () => api(log),
      () => log.push("fallback"),
    );
    t.show("error", "a");
    t.show("success", "b");
    await tick();
    expect(log).toEqual(["error:a", "success:b"]);
    t.show("message", "c");
    expect(log.at(-1)).toBe("message:c");
  });

  test("a failed load is not cached: the error still shows, the next toast retries", async () => {
    const log: string[] = [];
    const fallback: [ToastKind, string][] = [];
    let attempts = 0;
    const t = createToaster(
      async () => {
        attempts++;
        if (attempts === 1) throw new Error("offline");
        return api(log);
      },
      (k, m) => fallback.push([k, m]),
    );
    t.show("error", "perlu ditinjau");
    await tick();
    expect(fallback).toEqual([["error", "perlu ditinjau"]]);
    expect(log).toEqual([]);
    t.show("success", "lagi");
    await tick();
    expect(attempts).toBe(2);
    expect(log).toEqual(["success:lagi"]);
  });

  test("prefetch retries after a failure and loads once at a time", async () => {
    let attempts = 0;
    const t = createToaster(
      async () => {
        attempts++;
        if (attempts === 1) throw new Error("offline");
        return api([]);
      },
      () => undefined,
    );
    t.prefetch();
    t.prefetch();
    await tick();
    expect(attempts).toBe(1);
    t.prefetch();
    await tick();
    expect(attempts).toBe(2);
  });
});

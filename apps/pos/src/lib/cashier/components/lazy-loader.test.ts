import { describe, expect, test } from "bun:test";
import { createLazyLoader } from "./lazy-loader";

const tick = () => new Promise((r) => setTimeout(r, 0));

describe("lazy loader", () => {
  test("a double tap while loading starts one download", async () => {
    let calls = 0;
    const got: string[] = [];
    const l = createLazyLoader(
      async () => {
        calls++;
        return "ok";
      },
      (v) => got.push(v),
      () => undefined,
    );
    expect(l.start(true)).toBe(true);
    expect(l.start(true)).toBe(false);
    await tick();
    expect(l.start(true)).toBe(false); // finished: never again
    expect(calls).toBe(1);
    expect(got).toEqual(["ok"]);
  });

  test("a failed download is reported to a waiting person and the next tap retries", async () => {
    let calls = 0;
    const failures: boolean[] = [];
    const got: string[] = [];
    const l = createLazyLoader(
      async () => {
        calls++;
        if (calls === 1) throw new Error("offline");
        return "ok";
      },
      (v) => got.push(v),
      (wanted) => failures.push(wanted),
    );
    l.start(true);
    await tick();
    expect(failures).toEqual([true]);
    expect(l.start(true)).toBe(true);
    await tick();
    expect(calls).toBe(2);
    expect(got).toEqual(["ok"]);
  });

  test("a failed prefetch nobody waits for is reported as not wanted", async () => {
    const failures: boolean[] = [];
    const l = createLazyLoader(
      async () => {
        throw new Error("offline");
      },
      () => undefined,
      (w) => failures.push(w),
    );
    l.start(false);
    await tick();
    expect(failures).toEqual([false]);
  });
});

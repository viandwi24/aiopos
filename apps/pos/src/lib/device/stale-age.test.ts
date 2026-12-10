import { describe, expect, test } from "bun:test";
import { isStale, waitingAge } from "./stale-age";

const H = 3_600_000;

describe("waitingAge", () => {
  test("hours up to two days, then whole days", () => {
    expect(waitingAge(0, 25 * H)).toEqual({ unit: "hours", value: 25 });
    expect(waitingAge(0, 47 * H + 59 * 60_000)).toEqual({ unit: "hours", value: 47 });
    expect(waitingAge(0, 48 * H)).toEqual({ unit: "days", value: 2 });
    expect(waitingAge(0, 7 * 24 * H + H)).toEqual({ unit: "days", value: 7 });
  });

  test("never says 0 hours", () => {
    expect(waitingAge(0, 10 * 60_000)).toEqual({ unit: "hours", value: 1 });
    expect(waitingAge(H, 0)).toEqual({ unit: "hours", value: 1 });
  });
});

describe("isStale", () => {
  const waiting = (oldestPendingMs: number | null, pending = 1, staleQueue = false) => ({
    pending,
    oldestPendingMs,
    staleQueue,
  });

  test("the engine's own verdict counts", () => {
    expect(isStale(waiting(0, 1, true), 0)).toBe(true);
  });

  test("a status computed earlier turns stale by the screen's clock alone", () => {
    expect(isStale(waiting(0), 23 * H)).toBe(false);
    expect(isStale(waiting(0), 24 * H)).toBe(false); // longer than a day, not exactly a day
    expect(isStale(waiting(0), 24 * H + 1)).toBe(true);
  });

  test("nothing waiting is never stale", () => {
    expect(isStale(waiting(null, 0), 100 * H)).toBe(false);
    expect(isStale(waiting(0, 0), 100 * H)).toBe(false);
  });
});

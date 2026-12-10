import { describe, expect, test } from "bun:test";
import { createUuidv7, uuidv7Time } from "./uuid";

const V7 = /^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/;

describe("uuidv7", () => {
  const uuidv7 = createUuidv7();
  test("has the version 7 and variant bits", () => {
    for (let i = 0; i < 200; i++) expect(uuidv7()).toMatch(V7);
  });
  test("carries the creation time", () => {
    const uuidv7 = createUuidv7();
    const t = Date.UTC(2026, 11, 8, 3, 31, 7, 412);
    expect(uuidv7Time(uuidv7(t))).toBe(t);
  });
  test("ids are unique and sort in creation order, even inside one millisecond", () => {
    const uuidv7 = createUuidv7();
    const t = Date.now() + 10_000;
    const ids = Array.from({ length: 10_000 }, () => uuidv7(t));
    expect(new Set(ids).size).toBe(ids.length);
    expect([...ids].sort()).toEqual(ids);
  });
  test("a clock that goes backwards does not break the order", () => {
    const uuidv7 = createUuidv7();
    const t = Date.now() + 100_000;
    const a = uuidv7(t);
    const b = uuidv7(t - 60_000);
    expect(b > a).toBe(true);
  });
  test("a time that needs more than 32 bits of milliseconds still encodes", () => {
    const uuidv7 = createUuidv7();
    const t = 2 ** 40 + 12345;
    expect(uuidv7Time(uuidv7(t))).toBe(t);
  });
});

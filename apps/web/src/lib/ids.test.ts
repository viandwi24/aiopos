import { describe, expect, test } from "bun:test";
import { uuidv7 } from "./ids.js";

describe("uuidv7", () => {
  test("has version 7, the RFC variant, and the time in the first 48 bits", () => {
    const at = Date.UTC(2026, 11, 9, 10, 0, 0);
    const id = uuidv7(at);
    expect(id).toMatch(/^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/);
    expect(Number.parseInt(id.replace(/-/g, "").slice(0, 12), 16)).toBe(at);
  });

  test("two ids are different", () => {
    expect(uuidv7(1)).not.toBe(uuidv7(1));
  });
});

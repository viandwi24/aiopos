import { describe, expect, test } from "bun:test";
import { DEMO_STAFF } from "./demo";
import { checkPin } from "./pin/argon";

// The demo hashes are written out (so the demo build does not carry the hashing code). They must stay true.
describe("demo cashiers (FAKE PINs, demo build and tests only)", () => {
  for (const p of DEMO_STAFF) {
    test(`${p.name}: the stored hash matches the demo PIN and nothing else`, () => {
      expect(checkPin(p.pin, p.hash)).toBe("match");
      expect(checkPin("0000", p.hash)).toBe("mismatch");
    });
  }
});

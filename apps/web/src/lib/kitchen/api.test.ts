import { describe, expect, test } from "bun:test";
import { waitText } from "./api.js";

describe("waitText", () => {
  test("seconds, minutes, hours", () => {
    expect(waitText(0)).toBe("0 dtk");
    expect(waitText(45)).toBe("45 dtk");
    expect(waitText(60)).toBe("1 mnt");
    expect(waitText(12 * 60 + 29)).toBe("12 mnt");
    expect(waitText(3909)).toBe("1 j 05 mnt");
    expect(waitText(-5)).toBe("0 dtk");
  });
});

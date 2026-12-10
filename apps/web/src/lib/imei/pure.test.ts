import { describe, expect, test } from "bun:test";
import { appendSerial, luhnValid, parseSerials } from "./pure.js";

describe("imei pure helpers", () => {
  test("parseSerials splits, upper-cases and drops repeats", () => {
    expect(parseSerials("490154203237518\n356938035643809, sn-1;SN-1\t\n")).toEqual([
      "490154203237518",
      "356938035643809",
      "SN-1",
    ]);
    expect(parseSerials("  \n ")).toEqual([]);
  });
  test("luhn", () => {
    expect(luhnValid("490154203237518")).toBe(true);
    expect(luhnValid("490154203237519")).toBe(false);
    expect(luhnValid("")).toBe(false);
  });
  test("appendSerial adds once, on its own line", () => {
    expect(appendSerial("", "a1")).toBe("A1\n");
    expect(appendSerial("A1\n", "a1")).toBe("A1\n");
    expect(appendSerial("A1", "b2")).toBe("A1\nB2\n");
  });
});

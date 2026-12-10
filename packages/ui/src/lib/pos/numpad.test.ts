import { describe, expect, test } from "bun:test";
import { applyKey, digitsToAmount, keyFromEvent, type NumpadKey } from "./numpad";

const amount = { mode: "amount", maxLength: 12 } as const;
const pin = { mode: "pin", maxLength: 6 } as const;

function press(keys: NumpadKey[], rules: typeof amount | typeof pin): string {
  return keys.reduce((v, k) => applyKey(v, k, rules), "");
}

describe("applyKey", () => {
  test("types digits", () => {
    expect(press(["5", "0", "0", "0", "0"], amount)).toBe("50000");
  });
  test("00 adds two zeros; no leading zeros", () => {
    expect(press(["5", "00"], amount)).toBe("500");
    expect(press(["00"], amount)).toBe("0");
    expect(press(["0", "0", "7"], amount)).toBe("7");
  });
  test("back removes one, clear removes all", () => {
    expect(press(["1", "2", "back"], amount)).toBe("1");
    expect(press(["back"], amount)).toBe("");
    expect(press(["1", "2", "clear"], amount)).toBe("");
  });
  test("stops at the max length", () => {
    expect(press(Array(20).fill("9") as NumpadKey[], amount)).toBe("999999999999");
    expect(press(Array(10).fill("1") as NumpadKey[], pin)).toBe("111111");
  });
  test("a PIN keeps leading zeros and has no 00", () => {
    expect(press(["0", "0", "7"], pin)).toBe("007");
    expect(press(["1", "00"], pin)).toBe("1");
  });
  test("the largest amount stays a safe integer", () => {
    expect(Number.isSafeInteger(digitsToAmount("999999999999"))).toBe(true);
  });
});

describe("digitsToAmount / keyFromEvent", () => {
  test("empty is zero", () => {
    expect(digitsToAmount("")).toBe(0);
    expect(digitsToAmount("12500")).toBe(12500);
  });
  test("maps physical keys", () => {
    expect(keyFromEvent("7")).toBe("7");
    expect(keyFromEvent("Backspace")).toBe("back");
    expect(keyFromEvent("Enter")).toBe("enter");
    expect(keyFromEvent("a")).toBeNull();
  });
});

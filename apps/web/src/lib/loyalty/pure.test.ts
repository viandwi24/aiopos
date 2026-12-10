import { describe, expect, test } from "bun:test";
import {
  bpToPercent,
  formatTime,
  hasDay,
  multiplierText,
  parseScaled,
  parseTime,
  parseWhole,
  toggleDay,
} from "./pure.js";

describe("loyalty admin helpers", () => {
  test("days mask", () => {
    expect(hasDay(127, 6)).toBe(true);
    expect(hasDay(toggleDay(127, 2), 2)).toBe(false);
    expect(toggleDay(0, 5)).toBe(32);
  });
  test("time", () => {
    expect(parseTime("17:30")).toBe(1050);
    expect(parseTime("24:00")).toBe(1440);
    expect(parseTime("25:00")).toBeNull();
    expect(parseTime("")).toBeNull();
    expect(formatTime(1050)).toBe("17:30");
    expect(formatTime(null)).toBe("");
  });
  test("whole numbers", () => {
    expect(parseWhole("10.000")).toBe(10000);
    expect(parseWhole("1,5")).toBeNull();
    expect(parseWhole("-1")).toBeNull();
  });
  test("scaled decimals stay integers", () => {
    expect(parseScaled("1,25", 4)).toBe(12500);
    expect(parseScaled("10", 2)).toBe(1000);
    expect(parseScaled("7.5", 2)).toBe(750);
    expect(parseScaled("1,123", 2)).toBeNull();
  });
  test("display", () => {
    expect(bpToPercent(5000)).toBe("50");
    expect(bpToPercent(750)).toBe("7,5");
    expect(multiplierText(12500)).toBe("1,25");
    expect(multiplierText(10000)).toBe("1");
  });
});

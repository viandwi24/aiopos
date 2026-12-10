import { describe, expect, test } from "bun:test";
import { batchNames, nameTaken, nextNumber, parseSeats, validName } from "./rules";

describe("table rules", () => {
  test("names are 1 to 40 characters", () => {
    expect(validName("  Meja 1 ")).toBe(true);
    expect(validName("   ")).toBe(false);
    expect(validName("x".repeat(41))).toBe(false);
  });

  test("the next number follows the highest, not the count", () => {
    expect(nextNumber("Meja", [])).toBe(1);
    expect(nextNumber("Meja", ["Meja 9", "meja 10", "Teras"])).toBe(11);
    expect(nextNumber("Meja", ["Meja VIP", "Meja 2 A"])).toBe(1);
  });

  test("a batch counts up from the start and stays within 50", () => {
    expect(batchNames("Meja", 5, 3)).toEqual(["Meja 5", "Meja 6", "Meja 7"]);
    expect(batchNames("Meja", 1, 0)).toBeNull();
    expect(batchNames("Meja", 1, 51)).toBeNull();
    expect(batchNames("x".repeat(39), 1, 1)).toBeNull();
  });

  test("seats may stay empty", () => {
    expect(parseSeats("")).toBeNull();
    expect(parseSeats("4")).toBe(4);
    expect(parseSeats("0")).toBeUndefined();
    expect(parseSeats("abc")).toBeUndefined();
    expect(parseSeats("100")).toBeUndefined();
  });

  test("a taken name ignores case", () => {
    expect(nameTaken(" meja 1", ["Meja 1"])).toBe(true);
    expect(nameTaken("Meja 2", ["Meja 1"])).toBe(false);
  });
});

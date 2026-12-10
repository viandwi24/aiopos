import { describe, expect, test } from "bun:test";
import { coordinateText, mapUrl, parseCoordinate } from "./map.js";

describe("map point", () => {
  test("the link is a plain Google Maps search, no key", () => {
    expect(mapUrl(-6.9175, 107.6191)).toBe(
      "https://www.google.com/maps/search/?api=1&query=-6.9175,107.6191",
    );
  });
  test("coordinates are parsed and range checked", () => {
    expect(parseCoordinate(" -6,9175 ", 90)).toBe(-6.9175);
    expect(parseCoordinate("107.6191", 180)).toBe(107.6191);
    expect(parseCoordinate("", 90)).toBeNull();
    expect(parseCoordinate("91", 90)).toBe("invalid");
    expect(parseCoordinate("-181", 180)).toBe("invalid");
    expect(parseCoordinate("abc", 90)).toBe("invalid");
    expect(parseCoordinate("1e3", 180)).toBe("invalid");
  });
  test("an input shows at most six decimals", () => {
    expect(coordinateText(-6.91750001234)).toBe("-6.9175");
    expect(coordinateText(null)).toBe("");
  });
});

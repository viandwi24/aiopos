import { describe, expect, test } from "bun:test";
import { checkImage, formatBytes, usedPercent } from "./rules.js";

describe("checkImage", () => {
  test("takes JPEG and PNG within the limit", () => {
    expect(checkImage({ type: "image/jpeg", size: 1000 })).toBeNull();
    expect(checkImage({ type: "image/png", size: 2 * 1024 * 1024 })).toBeNull();
  });
  test("refuses other types, however small", () => {
    for (const type of ["image/svg+xml", "image/webp", "application/pdf", "text/html", ""])
      expect(checkImage({ type, size: 10 })).toBe("type");
  });
  test("refuses a file over the limit", () => {
    expect(checkImage({ type: "image/png", size: 2 * 1024 * 1024 + 1 })).toBe("tooLarge");
    expect(checkImage({ type: "image/png", size: 600 }, 500)).toBe("tooLarge");
  });
});

describe("formatBytes and usedPercent", () => {
  test("formats in Indonesian decimals", () => {
    expect(formatBytes(512)).toBe("512 B");
    expect(formatBytes(2048)).toBe("2 KB");
    expect(formatBytes(1536 * 1024)).toBe("1,5 MB");
    expect(formatBytes(524288000)).toBe("500 MB");
  });
  test("percent is whole and capped", () => {
    expect(usedPercent(0, 100)).toBe(0);
    expect(usedPercent(250, 1000)).toBe(25);
    expect(usedPercent(2000, 1000)).toBe(100);
    expect(usedPercent(5, 0)).toBe(0);
  });
});

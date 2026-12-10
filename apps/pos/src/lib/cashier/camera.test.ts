import { describe, expect, test } from "bun:test";
import { cameraSupported, Deduper, errorKind } from "./camera";

describe("Deduper", () => {
  test("the first sighting passes, repeats inside the window do not", () => {
    const d = new Deduper(2000);
    expect(d.accept("899", 0)).toBe(true);
    expect(d.accept("899", 250)).toBe(false);
    expect(d.accept("899", 1500)).toBe(false);
  });

  test("the window stays open while the code is still in view", () => {
    const d = new Deduper(2000);
    d.accept("899", 0);
    d.accept("899", 1900);
    expect(d.accept("899", 3500)).toBe(false);
  });

  test("a gap longer than the window lets the same code through again", () => {
    const d = new Deduper(2000);
    d.accept("899", 0);
    expect(d.accept("899", 2500)).toBe(true);
  });

  test("a different code passes at once", () => {
    const d = new Deduper(2000);
    d.accept("899", 0);
    expect(d.accept("123", 100)).toBe(true);
  });
});

describe("errorKind", () => {
  test("maps browser errors to what the cashier can act on", () => {
    expect(errorKind({ name: "NotAllowedError" })).toBe("denied");
    expect(errorKind({ name: "NotFoundError" })).toBe("no_camera");
    expect(errorKind(new Error("boom"))).toBe("failed");
    expect(errorKind(null)).toBe("failed");
  });
});

describe("cameraSupported", () => {
  test("is false where there is no BarcodeDetector", () => {
    expect(cameraSupported()).toBe(false);
  });
});

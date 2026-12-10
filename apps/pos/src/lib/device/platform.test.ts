import { describe, expect, test } from "bun:test";
import { detectPlatform } from "./platform";

describe("platform of the device", () => {
  test("the Android wrapper reports android", () => {
    expect(
      detectPlatform({
        userAgent: "Mozilla/5.0 (Linux; Android 14)",
        capacitor: { isNativePlatform: () => true },
      }),
    ).toBe("android");
  });
  test("iPhone and iPad browsers are ios_web", () => {
    expect(detectPlatform({ userAgent: "Mozilla/5.0 (iPad; CPU OS 17_0 like Mac OS X)" })).toBe("ios_web");
  });
  test("an Android browser outside the wrapper is plain web", () => {
    expect(
      detectPlatform({
        userAgent: "Mozilla/5.0 (Linux; Android 14) Chrome/130",
        capacitor: { isNativePlatform: () => false },
      }),
    ).toBe("web");
  });
  test("a laptop is desktop_web", () => {
    expect(detectPlatform({ userAgent: "Mozilla/5.0 (X11; Linux x86_64) Chrome/130" })).toBe("desktop_web");
  });
});

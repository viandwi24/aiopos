import { describe, expect, test } from "bun:test";
import { type InstallEnv, isIosBrowser, needsHomeScreen } from "./install";

const IPAD =
  "Mozilla/5.0 (iPad; CPU OS 17_4 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.4 Mobile/15E148 Safari/604.1";
const IPAD_AS_MAC =
  "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.4 Safari/605.1.15";
const ANDROID =
  "Mozilla/5.0 (Linux; Android 13; SM-X200) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0 Safari/537.36";

const env = (over: Partial<InstallEnv>): InstallEnv => ({
  userAgent: ANDROID,
  maxTouchPoints: 5,
  standalone: false,
  native: false,
  ...over,
});

describe("isIosBrowser", () => {
  test("iPhone, iPad and iPod say so in the user agent", () => {
    expect(isIosBrowser({ userAgent: IPAD, maxTouchPoints: 5 })).toBe(true);
    expect(
      isIosBrowser({
        userAgent: "Mozilla/5.0 (iPhone; CPU iPhone OS 17_4 like Mac OS X)",
        maxTouchPoints: 5,
      }),
    ).toBe(true);
  });

  test("iPadOS posing as a Mac is told apart from a real Mac by its touch screen", () => {
    expect(isIosBrowser({ userAgent: IPAD_AS_MAC, maxTouchPoints: 5 })).toBe(true);
    expect(isIosBrowser({ userAgent: IPAD_AS_MAC, maxTouchPoints: 0 })).toBe(false);
  });

  test("Android is not iOS", () => {
    expect(isIosBrowser({ userAgent: ANDROID, maxTouchPoints: 5 })).toBe(false);
  });
});

describe("needsHomeScreen", () => {
  test("an iPad in a Safari tab must add the app to the Home Screen first", () => {
    expect(needsHomeScreen(env({ userAgent: IPAD }))).toBe(true);
    expect(needsHomeScreen(env({ userAgent: IPAD_AS_MAC }))).toBe(true);
  });

  test("opened from the Home Screen, it may pair", () => {
    expect(needsHomeScreen(env({ userAgent: IPAD, standalone: true }))).toBe(false);
  });

  test("Android, laptops and the Android wrapper are never asked", () => {
    expect(needsHomeScreen(env({}))).toBe(false);
    expect(needsHomeScreen(env({ userAgent: IPAD_AS_MAC, maxTouchPoints: 0 }))).toBe(false);
    expect(needsHomeScreen(env({ userAgent: IPAD, native: true }))).toBe(false);
  });
});

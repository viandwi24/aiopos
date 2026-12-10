import { describe, expect, test } from "bun:test";
import { messages } from "#lib";
import { MODULE_ICONS, moduleHref, moduleIconName } from "./module-icons.js";

describe("module icons", () => {
  test("every module the messages know has its own icon", () => {
    for (const key of Object.keys(messages.platform.modules.known)) {
      expect(MODULE_ICONS[key as keyof typeof MODULE_ICONS], key).toBeDefined();
    }
  });
  test("an unknown key falls back to an icon and has no page", () => {
    expect(moduleIconName("x.unknown")).toBe("PuzzlePiece");
    expect(moduleHref("x.unknown")).toBeNull();
  });
  test("every link points inside the admin", () => {
    for (const key of Object.keys(MODULE_ICONS)) {
      const href = moduleHref(key);
      if (href !== null) expect(href.startsWith("/admin")).toBe(true);
    }
  });
});

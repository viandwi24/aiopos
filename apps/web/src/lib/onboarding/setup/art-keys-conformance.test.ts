import { describe, expect, test } from "bun:test";
import { existsSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { MODULE_SETUPS } from "./modules/index.js";
import { SUBTYPES } from "./subtypes.js";

// Part 3 of ONB-2 step 5: every illustration key used by the engine exists in art-keys.ts. Skipped until ONB-4 adds it.
const artKeysFile = join(import.meta.dir, "art-keys.ts");
const present = existsSync(artKeysFile);

describe.skipIf(!present)("illustration keys exist in art-keys.ts", () => {
  const source = present ? readFileSync(artKeysFile, "utf8") : "";
  const has = (key: string) =>
    source.includes(`"${key}"`) || source.includes(`'${key}'`) || source.includes(`\`${key}\``);

  test("module illustrations", () => {
    for (const s of Object.values(MODULE_SETUPS)) expect(has(s.illustration)).toBe(true);
    expect(has("module-generic")).toBe(true);
  });

  test("shop kind illustrations", () => {
    for (const s of SUBTYPES) expect(has(s.art)).toBe(true);
  });
});

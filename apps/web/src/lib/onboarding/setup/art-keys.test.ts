import { describe, expect, test } from "bun:test";
import { existsSync, readdirSync, readFileSync, statSync } from "node:fs";
import { join } from "node:path";
import { MODULE_ICONS } from "../../platform/module-icons.js";
import { ART_BUDGET_BYTES, ART_KEYS, artKey, moduleArtKey, typeArtKey } from "./art-keys.js";

const ROOT = join(import.meta.dir, "../../../../../..");
const DOC = readFileSync(join(ROOT, "docs/design/illustrations.md"), "utf8");
const ASSETS = join(import.meta.dir, "../../assets/illustrations");
const FOLDERS = ["modules", "types", "steps", "empty"] as const;

/** Keys of the first column of every table row in the doc (a row starts with | `key` |). */
function docKeys(): string[] {
  return DOC.split("\n")
    .filter((l) => /^\| `[a-z0-9-]+` \|/.test(l))
    .map((l) => l.split("|")[1]?.trim().replaceAll("`", "") ?? "");
}

describe("art keys vs docs/design/illustrations.md", () => {
  test("49 keys, no duplicates", () => {
    expect(ART_KEYS.length).toBe(49);
    expect(new Set(ART_KEYS.map((a) => a.key)).size).toBe(49);
  });
  test("every key of the doc is in art-keys.ts and the other way round", () => {
    const fromDoc = docKeys().sort();
    const fromCode = ART_KEYS.map((a) => a.key).sort();
    expect(fromCode).toEqual(fromDoc);
  });
  test("shape follows the folder (modules and steps 16:9, types and empty 1:1)", () => {
    for (const a of ART_KEYS) {
      expect(a.shape, a.key).toBe(a.folder === "modules" || a.folder === "steps" ? "h" : "s");
    }
  });
  test("fallback icons match the doc table", () => {
    for (const line of DOC.split("\n").filter((l) => /^\| `[a-z0-9-]+` \|/.test(l))) {
      const cols = line.split("|").map((c) => c.trim().replaceAll("`", ""));
      const a = artKey(cols[1] ?? "");
      expect(a, line).toBeDefined();
      expect(cols.includes(a?.icon ?? "?"), `${a?.key} icon`).toBe(true);
    }
  });
  test("every fallback icon exists in the installed phosphor-svelte", () => {
    const lib = join(import.meta.dir, "../../../../node_modules/phosphor-svelte/lib");
    for (const a of ART_KEYS)
      expect(existsSync(join(lib, `${a.icon}.svelte`)), `${a.key}: ${a.icon}`).toBe(true);
  });
  test("art-icons.ts has a component for every icon used", () => {
    const src = readFileSync(join(import.meta.dir, "art-icons.ts"), "utf8");
    for (const a of ART_KEYS) expect(src.includes(`  ${a.icon}: ${a.icon}Icon,`), a.icon).toBe(true);
  });
});

describe("art keys vs MODULE_ICONS", () => {
  test("every registered module has its own image key or uses module-generic", () => {
    for (const [mod, icon] of Object.entries(MODULE_ICONS)) {
      const k = moduleArtKey(mod);
      const a = artKey(k);
      expect(a, mod).toBeDefined();
      if (k === "module-generic") expect(a?.icon).toBe("PuzzlePiece");
      else expect(a?.icon, mod).toBe(icon);
    }
  });
  test("an unknown module uses module-generic, an unknown type type-lainnya", () => {
    expect(moduleArtKey("x.future")).toBe("module-generic");
    expect(moduleArtKey("fnb.qr_order")).toBe("module-fnb-qr-order");
    expect(typeArtKey("warung_makan")).toBe("type-warung-makan");
    expect(typeArtKey("nope")).toBe("type-lainnya");
  });
});

describe("image files", () => {
  test("each folder exists and only holds known keys", () => {
    for (const folder of FOLDERS) {
      expect(existsSync(join(ASSETS, folder)), folder).toBe(true);
      const known = new Set(ART_KEYS.filter((a) => a.folder === folder).map((a) => a.key));
      for (const f of readdirSync(join(ASSETS, folder))) {
        if (f === ".gitkeep") continue;
        const m = /^(.+?)(-sm)?\.(webp|png)$/.exec(f);
        expect(m, `${folder}/${f}: name must be <key>.webp or <key>-sm.webp`).not.toBeNull();
        expect(known.has(m?.[1] ?? ""), `${folder}/${f}: unknown key`).toBe(true);
      }
    }
  });
  test("size budget: H at most 70 KB, S at most 35 KB (passes on empty folders)", () => {
    for (const a of ART_KEYS) {
      for (const f of [`${a.key}.webp`, `${a.key}-sm.webp`]) {
        const p = join(ASSETS, a.folder, f);
        if (!existsSync(p)) continue;
        expect(statSync(p).size, `${a.folder}/${f}`).toBeLessThanOrEqual(ART_BUDGET_BYTES[a.shape]);
      }
    }
  });
});

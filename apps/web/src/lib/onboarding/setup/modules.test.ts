import { describe, expect, test } from "bun:test";
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { messages } from "../../messages/index.js";
import { MODULE_ICONS } from "../../platform/module-icons.js";
import { GENERIC_MODULES, MODULE_SETUPS } from "./modules/index.js";
import { setupText } from "./text.js";

const API_MODULES = join(import.meta.dir, "../../../../../api/internal/modules");

/** Keys of the modules the Go API registers: `const Key = "..."` in each module package. */
function registeredKeys(): string[] {
  const keys: string[] = [];
  for (const dir of readdirSync(API_MODULES, { withFileTypes: true })) {
    if (!dir.isDirectory()) continue;
    for (const sub of ["", "api"]) {
      let files: string[] = [];
      try {
        files = readdirSync(join(API_MODULES, dir.name, sub)).filter(
          (f) => f.endsWith(".go") && !f.endsWith("_test.go"),
        );
      } catch {
        continue;
      }
      for (const f of files) {
        const m = /^const Key = "([a-z_.]+)"/m.exec(
          readFileSync(join(API_MODULES, dir.name, sub, f), "utf8"),
        );
        if (m?.[1]) keys.push(m[1]);
      }
    }
  }
  return keys;
}

describe("module entries", () => {
  test("every module the Go API registers has an entry (18)", () => {
    const keys = registeredKeys();
    expect(keys.length).toBe(18);
    for (const k of keys) expect(MODULE_SETUPS[k]).toBeDefined();
    expect(Object.keys(MODULE_SETUPS).sort()).toEqual([...keys].sort());
  });

  test("every module of MODULE_ICONS has an entry or a stated generic reason", () => {
    for (const k of Object.keys(MODULE_ICONS)) {
      const reason = GENERIC_MODULES[k];
      if (MODULE_SETUPS[k]) expect(reason).toBeUndefined();
      else expect(reason && reason.length > 10).toBe(true);
    }
  });

  test("key, illustration and message keys are consistent", () => {
    for (const [key, s] of Object.entries(MODULE_SETUPS)) {
      expect(s.key).toBe(key);
      expect(s.illustration).toBe(`module-${key.replace(/[._]/g, "-")}`);
      expect(setupText(s.questionKey)).not.toBe(s.questionKey);
      expect(setupText(s.descriptionKey)).not.toBe(s.descriptionKey);
      expect(s.effects[0]).toEqual({ kind: "enable_module" });
      for (const e of s.effects) {
        if (e.kind !== "call") continue;
        for (const id of e.from) expect(s.inline?.some((i) => i.id === id)).toBe(true);
      }
      for (const i of s.inline ?? []) expect(setupText(i.labelKey)).not.toBe(i.labelKey);
      for (const n of s.nextSteps ?? []) expect(setupText(n.labelKey)).not.toBe(n.labelKey);
    }
  });

  test("dependsOn mirrors the server (fnb.qr_order needs fnb.tables, nothing else depends)", () => {
    for (const [key, s] of Object.entries(MODULE_SETUPS)) {
      expect(s.dependsOn).toEqual(key === "fnb.qr_order" ? ["fnb.tables"] : []);
      for (const d of s.dependsOn) expect(MODULE_SETUPS[d]).toBeDefined();
    }
  });

  test("weights are unique so card order is stable", () => {
    const w = Object.values(MODULE_SETUPS).map((s) => s.weight);
    expect(new Set(w).size).toBe(w.length);
  });

  test("marketplace is honest about being a mock; nothing else is", () => {
    for (const [key, s] of Object.entries(MODULE_SETUPS))
      expect(s.honesty === "mock").toBe(key === "sales.marketplace");
  });

  test("daily tally has no fit for any kind", () => {
    expect(MODULE_SETUPS["insights.daily_tally"]?.fit).toEqual({});
  });
});

describe("setup messages", () => {
  const text = JSON.stringify(messages.setup);

  test("module texts match the spec table word for word (spot checks)", () => {
    expect(messages.setup.modules.fnb_tables.question).toBe("Toko Anda mau ada meja?");
    expect(messages.setup.modules.fnb_qr_order.description).toBe(
      "Pelanggan memindai QR di meja, memilih menu, lalu mengirim. Kasir tinggal menerima.",
    );
    expect(messages.setup.modules.sales_marketplace.description).toContain("mode uji");
  });

  test("shop kinds: 16 labels", () => {
    expect(Object.keys(messages.setup.subtypes)).toHaveLength(16);
  });

  test("no percentage, rate or price in the texts", () => {
    expect(text).not.toMatch(/\d\s*%/);
    expect(text).not.toMatch(/Rp\s?\d/);
  });

  test("setupText returns the path itself for an unknown key", () => {
    expect(setupText("setup.nope.nothing")).toBe("setup.nope.nothing");
  });
});

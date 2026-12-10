import { describe, expect, test } from "bun:test";
import { pickCards } from "./cards.js";
import {
  countsOf,
  effectivePlan,
  enterStep,
  fullPlan,
  quickAnswers,
  stepError,
  toggleItem,
  visibleSteps,
} from "./flow.js";
import { fromServerAnswers, toServerAnswers } from "./persist.js";
import { buildPlan, emptyAnswers } from "./plan.js";
import { groupRows } from "./summary.js";
import { currentState, serverModules } from "./testkit.js";
import type { SetupAnswers } from "./types-plan.js";

const cur = (active: string[] = []) => currentState({ modules: serverModules(active) });
const ids = (a: SetupAnswers, c = cur(), excluded: string[] = []) =>
  effectivePlan(a, c, excluded).items.map((i) => i.id);

describe("CORE-37 wizard flow", () => {
  test("CORE-37 fast path: type then six taps of defaults enables no module", () => {
    const c = cur();
    let a = emptyAnswers(c, "jajanan");
    for (const step of ["scale", "selling", "payments", "staff", "modules", "summary"] as const) {
      expect(stepError("type", a, { ...c, preset: "fnb" }, true)).toBeNull();
      a = enterStep(step, a, c);
    }
    const plan = effectivePlan(a, c, []);
    expect(plan.modulesToEnable).toEqual([]);
    expect(plan.items.some((i) => i.kind === "module_enable")).toBe(false);
    expect(plan.items.every((i) => i.kind !== "staff")).toBe(true);
  });

  test("CORE-37 kafe + dine in: Meja card yes with 10 tables, plan enables tables and makes Meja 1..10", () => {
    const c = cur();
    let a: SetupAnswers = { ...emptyAnswers(c, "kafe"), selling: ["dine_in" as const, "takeaway" as const] };
    a = enterStep("modules", a, c);
    expect(a.modules["fnb.tables"]).toEqual({ answer: "yes", inputs: { count: 10 } });
    const items = effectivePlan(a, c, []).items;
    expect(items.find((i) => i.id === "module:fnb.tables")).toBeDefined();
    const input = items.find((i) => i.kind === "module_input");
    expect(input && input.kind === "module_input" ? input.values.count : null).toBe(10);
  });

  test("CORE-37 QR pulls Meja, in order, and unticking Meja takes QR with it", () => {
    const c = cur();
    const a: SetupAnswers = {
      ...emptyAnswers(c, "kafe"),
      modules: { "fnb.qr_order": { answer: "yes", inputs: {} } },
    };
    const full = fullPlan(a, c);
    expect(full.modulesToEnable).toEqual(["fnb.tables", "fnb.qr_order"]);
    const tables = full.items.find((i) => i.id === "module:fnb.tables");
    expect(tables?.kind === "module_enable" ? tables.pulledBy : []).toEqual(["fnb.qr_order"]);
    const off = toggleItem(full, c, [], "module:fnb.tables", false);
    expect(off).toContain("module:fnb.qr_order");
    expect(ids(a, c, off).filter((x) => x.startsWith("module:"))).toEqual([]);
    const back = toggleItem(full, c, off, "module:fnb.qr_order", true);
    expect(back).not.toContain("module:fnb.tables");
  });

  test("CORE-37 rerun never disables or archives, active modules show as active without answers", () => {
    const c = cur(["fnb.tables"]);
    const a = enterStep("modules", { ...emptyAnswers(c, "kafe"), selling: ["dine_in"] }, c);
    const cards = pickCards(a, c.modules);
    expect([...cards.main, ...cards.more].find((x) => x.key === "fnb.tables")?.active).toBe(true);
    for (const item of fullPlan(a, c).items) {
      expect(["disable", "archive"]).not.toContain(item.kind);
    }
    expect(ids(a, c).some((x) => x === "module:fnb.tables")).toBe(false);
  });

  test("CORE-37 tax: yes without a number cannot continue, nothing prefilled", () => {
    const c = cur();
    const a = emptyAnswers(c, "kafe");
    expect(a.tax.taxPercent).toBe("");
    const yes = { ...a, tax: { ...a.tax, mode: "yes" as const } };
    expect(stepError("payments", yes, c, true)).toBe("taxNumber");
    expect(stepError("payments", { ...yes, tax: { ...yes.tax, taxPercent: "x" } }, c, true)).toBe(
      "taxFormat",
    );
    expect(stepError("payments", { ...yes, tax: { ...yes.tax, taxPercent: "10" } }, c, true)).toBeNull();
  });

  test("CORE-37 preset change asks before continuing", () => {
    const c = cur();
    const a = emptyAnswers(c, "kafe");
    expect(stepError("type", a, c, false)).toBe("presetUndecided");
    expect(stepError("type", a, c, true)).toBeNull();
    expect(stepError("type", emptyAnswers(c), c, false)).toBe("typeRequired");
  });

  test("CORE-37 suggestions keep the owner's cashiers and answer no module", () => {
    const c = cur();
    const base = {
      ...emptyAnswers(c, "kafe"),
      staff: { mode: "team" as const, created: [{ id: "x", name: "Ani" }] },
    };
    const q = quickAnswers(base, c);
    expect(q.staff.created).toHaveLength(1);
    expect(q.modules).toEqual({});
    expect(q.selling).toEqual(["dine_in", "takeaway"]);
  });

  test("CORE-37 visible steps follow permissions", () => {
    expect(visibleSteps({ staff: true, modules: true })).toHaveLength(7);
    expect(visibleSteps({ staff: false, modules: true })).not.toContain("staff");
    expect(visibleSteps({ staff: true, modules: false })).not.toContain("modules");
  });

  test("CORE-37 counts for complete", () => {
    const c = cur();
    const a: SetupAnswers = {
      ...emptyAnswers(c, "kafe"),
      modules: { "fnb.tables": { answer: "yes", inputs: { count: 3 } } },
    };
    const plan = effectivePlan(a, c, []);
    const results = plan.items.map((i, n) => ({
      id: i.id,
      status: n === 0 ? ("failed" as const) : ("ok" as const),
    }));
    const counts = countsOf(plan, results);
    expect(counts.items_failed).toBe(1);
    expect(counts.items_ok).toBe(plan.items.length - 1);
  });

  test("CORE-37 summary groups rows as the spec names them and never lists a PIN", () => {
    const c = cur();
    const a: SetupAnswers = {
      ...emptyAnswers(c, "kafe"),
      modules: { "fnb.tables": { answer: "yes", inputs: { count: 4 } } },
      staff: { mode: "team", created: [{ id: "s1", name: "Ani" }] },
    };
    const groups = groupRows(buildPlan(a, c), c);
    expect(groups.map((g) => g.id)).toEqual(["modules"]);
    expect(groups[0]?.rows.map((r) => r.text)).toContain("Buat 4 meja (Meja 1 sampai Meja 4)");
  });
});

describe("CORE-37 saved progress", () => {
  test("CORE-37 answers round trip and resume keeps the step data", () => {
    const c = cur();
    const a: SetupAnswers = {
      ...emptyAnswers(c, "kafe"),
      confirmPresetChange: true,
      team: "small",
      selling: ["dine_in"],
      tax: { mode: "yes", name: "PB", taxPercent: "10", servicePercent: "", inclusive: true },
      staff: { mode: "team", created: [{ id: "s1", name: "Ani" }] },
      modules: {
        "fnb.tables": { answer: "yes", inputs: { count: 6 } },
        "retail.price_types": { answer: "later", inputs: {} },
      },
      categories: [{ name: "Kopi", enabled: false }],
      skipped: ["scale"],
    };
    const json = toServerAnswers(a, { excluded: ["module:x"], presetDecided: true });
    const back = fromServerAnswers(JSON.parse(JSON.stringify(json)), c);
    expect(back.answers).toEqual({ ...a, payments: back.answers.payments });
    expect(back.extras).toEqual({ excluded: ["module:x"], presetDecided: true });
  });

  test("CORE-37 stored answers have no forbidden key and no PIN field at any depth", () => {
    const c = cur();
    const a: SetupAnswers = {
      ...emptyAnswers(c, "kafe"),
      staff: { mode: "team", created: [{ id: "s1", name: "Ani" }] },
      payments: { cash: true, voucher_token: true },
    };
    const text = JSON.stringify(toServerAnswers(a, { excluded: [], presetDecided: false }));
    const keys = [...text.matchAll(/"([^"]+)":/g)].map((m) => m[1] as string);
    const bad = /(^|[_.-])(pin|password|passcode|sandi|rekening|secret|token|cvv)([_.-]|$)/;
    expect(keys.filter((k) => bad.test(k))).toEqual([]);
    expect(text.length).toBeLessThan(8192);
  });

  test("CORE-37 a damaged server answer falls back to the starting answers", () => {
    const c = cur();
    const back = fromServerAnswers({ subtype: "nope", selling: 5, modules: { "fnb.tables": "maybe" } }, c);
    expect(back.answers.subtype).toBeNull();
    expect(back.answers.selling).toBeNull();
    expect(back.answers.modules).toEqual({});
  });

  test("CORE-37 nesting stays within the server's four levels", () => {
    const c = cur();
    const a: SetupAnswers = {
      ...emptyAnswers(c, "kafe"),
      modules: { "retail.price_types": { answer: "yes", inputs: { names: ["Umum"] } } },
    };
    const json = toServerAnswers(a, { excluded: [], presetDecided: false });
    const depth = (v: unknown, d = 1): number =>
      Array.isArray(v)
        ? Math.max(d, ...v.map((x) => depth(x, d + 1)))
        : v && typeof v === "object"
          ? Math.max(d, ...Object.values(v).map((x) => depth(x, d + 1)))
          : d;
    for (const value of Object.values(json)) expect(depth(value)).toBeLessThanOrEqual(4);
  });
});

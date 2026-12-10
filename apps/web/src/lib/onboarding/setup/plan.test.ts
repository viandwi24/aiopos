import { describe, expect, test } from "bun:test";
import { defaultModuleAnswers, pickCards, setModuleAnswer } from "./cards.js";
import { buildPlan, emptyAnswers, normalizeSlug, suggestedAnswers, validateTax } from "./plan.js";
import { SUBTYPES } from "./subtypes.js";
import { currentState, KEYS, serverModules } from "./testkit.js";
import type { CurrentState, PlanItem, SetupAnswers } from "./types-plan.js";

const kinds = (items: PlanItem[]) => items.map((i) => i.kind);
const cur = (over: Partial<CurrentState> = {}) => currentState(over);

describe("defaults enable nothing (TestSetupDefaultsEnableNothing)", () => {
  for (const { key } of SUBTYPES) {
    test(`${key}: suggested answers enable no module and write no tax`, () => {
      const current = cur({ preset: "other" });
      const plan = buildPlan(suggestedAnswers(key, current), current);
      expect(plan.items.filter((i) => i.kind === "module_enable" || i.kind === "module_input")).toEqual([]);
      expect(plan.items.some((i) => i.kind === "tax_fee")).toBe(false);
      expect(plan.modulesToEnable).toEqual([]);
    });
  }

  test("jajanan on a re-run: defaults give only categories", () => {
    const current = cur({ preset: "fnb", categories: [] });
    const plan = buildPlan(suggestedAnswers("jajanan", current), current);
    expect(new Set(kinds(plan.items))).toEqual(new Set(["category"]));
    expect(
      plan.items.filter((i) => i.kind === "category").map((i) => (i.kind === "category" ? i.name : "")),
    ).toEqual(["Jajanan", "Minuman", "Tambahan"]);
  });
});

describe("modules", () => {
  test("only an explicit yes enables a module", () => {
    const current = cur();
    let a = suggestedAnswers("kafe", current);
    expect(buildPlan(a, current).modulesToEnable).toEqual([]);
    a = setModuleAnswer(a, "fnb.kitchen", "yes", current.modules);
    expect(buildPlan(a, current).modulesToEnable).toEqual(["fnb.kitchen"]);
  });

  test("kafe + dine in: tables preselected, yes creates tables 1..10 after enabling it", () => {
    const current = cur({ preset: "fnb" });
    const base = { ...emptyAnswers(current, "kafe"), selling: ["dine_in" as const, "takeaway" as const] };
    const cards = pickCards(base, current.modules);
    const a = { ...base, modules: defaultModuleAnswers([...cards.main, ...cards.more]) };
    const plan = buildPlan(a, current);
    const ids = plan.items.map((i) => i.id);
    expect(ids.indexOf("module:fnb.tables")).toBeGreaterThanOrEqual(0);
    const input = plan.items.find((i) => i.kind === "module_input");
    expect(input).toMatchObject({ moduleKey: "fnb.tables", values: { count: 10 } });
    expect(ids.indexOf("module:fnb.tables")).toBeLessThan(ids.indexOf(input?.id ?? ""));
    expect(plan.items.find((i) => i.kind === "cashier_setting")).toMatchObject({
      patch: { order_types_enabled: true },
    });
  });

  test("qr order pulls tables in first and says so", () => {
    const current = cur();
    const a = setModuleAnswer(emptyAnswers(current, "kafe"), "fnb.qr_order", "yes", current.modules);
    const plan = buildPlan(a, current);
    expect(plan.modulesToEnable).toEqual(["fnb.tables", "fnb.qr_order"]);
    const tables = plan.items.find((i) => i.id === "module:fnb.tables");
    expect(tables).toMatchObject({ pulledBy: ["fnb.qr_order"] });
    // The tables module was pulled in, not answered: no table count input is invented.
    expect(plan.items.some((i) => i.kind === "module_input")).toBe(false);
  });

  test("order follows depends_on even when qr is answered before tables", () => {
    const current = cur();
    let a = setModuleAnswer(emptyAnswers(current, "kafe"), "fnb.qr_order", "yes", current.modules);
    a = setModuleAnswer(a, "fnb.tables", "yes", current.modules);
    expect(buildPlan(a, current).modulesToEnable).toEqual(["fnb.tables", "fnb.qr_order"]);
  });

  test("a module that is already active is never planned again", () => {
    const current = cur({ modules: serverModules(["fnb.tables"]) });
    let a = setModuleAnswer(emptyAnswers(current, "kafe"), "fnb.tables", "yes", serverModules());
    a = setModuleAnswer(a, "fnb.qr_order", "yes", serverModules());
    const plan = buildPlan(a, current);
    expect(plan.modulesToEnable).toEqual(["fnb.qr_order"]);
    expect(plan.items.some((i) => i.kind === "module_input")).toBe(false);
  });

  test("inline inputs: online channels, storefront address, price type names", () => {
    const current = cur();
    let a = emptyAnswers(current, "toko_online");
    a = setModuleAnswer(a, "sales.online_orders", "yes", current.modules);
    a = setModuleAnswer(a, "sales.storefront", "yes", current.modules, { slug: "Toko Maju Jaya!" });
    a = setModuleAnswer(a, "retail.price_types", "yes", current.modules, {
      names: ["Reseller", "Bukan Pilihan"],
    });
    const values = Object.fromEntries(
      buildPlan(a, current)
        .items.filter((i) => i.kind === "module_input")
        .map((i) => [
          i.kind === "module_input" ? i.moduleKey : "",
          i.kind === "module_input" ? i.values : {},
        ]),
    );
    expect(values["sales.online_orders"]).toEqual({ default_channels: true });
    expect(values["sales.storefront"]).toEqual({ slug: "toko-maju-jaya" });
    expect(values["retail.price_types"]).toEqual({ names: ["Reseller"] });
  });

  test("an empty store address or unchecked channel box makes no input item", () => {
    const current = cur();
    let a = setModuleAnswer(emptyAnswers(current, "toko_online"), "sales.storefront", "yes", current.modules);
    a = setModuleAnswer(a, "sales.online_orders", "yes", current.modules, { default_channels: false });
    const plan = buildPlan(a, current);
    expect(plan.modulesToEnable.sort()).toEqual(["sales.online_orders", "sales.storefront"]);
    expect(plan.items.some((i) => i.kind === "module_input")).toBe(false);
  });

  test("table count is clamped to the card limits", () => {
    const current = cur();
    const a = setModuleAnswer(emptyAnswers(current, "kafe"), "fnb.tables", "yes", current.modules, {
      count: 99,
    });
    expect(buildPlan(a, current).items.find((i) => i.kind === "module_input")).toMatchObject({
      values: { count: 40 },
    });
  });

  test("answers for a module the server does not list are ignored", () => {
    const current = cur();
    const a: SetupAnswers = {
      ...emptyAnswers(current, "kafe"),
      modules: { "gone.module": { answer: "yes", inputs: {} } },
    };
    expect(buildPlan(a, current).modulesToEnable).toEqual([]);
  });
});

describe("never takes anything away", () => {
  test("re-running never yields a disable, archive or delete item", () => {
    const current = cur({ modules: serverModules(KEYS), categories: ["Kopi"], preset: "fnb" });
    for (const { key } of SUBTYPES) {
      const plan = buildPlan(suggestedAnswers(key, current), current);
      for (const item of plan.items) {
        expect([
          "preset",
          "cashier_setting",
          "payment_method",
          "tax_fee",
          "module_enable",
          "module_input",
          "category",
          "staff",
        ]).toContain(item.kind);
        if (item.kind === "payment_method") expect(item.active).toBe(true);
      }
      expect(plan.items.some((i) => i.kind === "module_enable")).toBe(false);
    }
  });

  test("methods are only ever switched on, never off", () => {
    const current = cur({
      paymentMethods: [
        { code: "cash", name: "Tunai", kind: "cash", active: true },
        { code: "card", name: "Kartu", kind: "manual", active: true },
        { code: "transfer", name: "Transfer", kind: "manual", active: false },
      ],
    });
    const a: SetupAnswers = {
      ...emptyAnswers(current, "kafe"),
      payments: { cash: false, card: false, transfer: true },
    };
    const items = buildPlan(a, current).items.filter((i) => i.kind === "payment_method");
    expect(items).toEqual([
      { id: "payment:transfer", group: "payments", kind: "payment_method", code: "transfer", active: true },
    ]);
  });

  test("QRIS is never switched in the wizard", () => {
    const current = cur();
    const a: SetupAnswers = { ...emptyAnswers(current, "kafe"), payments: { cash: true, qris: true } };
    expect(buildPlan(a, current).items.some((i) => i.kind === "payment_method")).toBe(false);
  });
});

describe("preset", () => {
  test("changed only when the kind derives another preset and the owner confirmed", () => {
    const current = cur({ preset: "retail" });
    const a = emptyAnswers(current, "kafe");
    expect(buildPlan(a, current).items.some((i) => i.kind === "preset")).toBe(false);
    expect(buildPlan({ ...a, confirmPresetChange: true }, current).items[0]).toMatchObject({
      kind: "preset",
      preset: "fnb",
    });
    const same = cur({ preset: "fnb" });
    expect(buildPlan({ ...a, confirmPresetChange: true }, same).items.some((i) => i.kind === "preset")).toBe(
      false,
    );
  });
});

describe("tax and fees", () => {
  test("no default value: empty tax answer writes nothing", () => {
    const current = cur();
    const a = emptyAnswers(current, "kafe");
    expect(a.tax).toEqual({ mode: "no", name: "", taxPercent: "", servicePercent: "", inclusive: null });
    expect(buildPlan(a, current).items.some((i) => i.kind === "tax_fee")).toBe(false);
  });

  test("yes without a number cannot continue", () => {
    expect(
      validateTax({ mode: "yes", name: "", taxPercent: "", servicePercent: "", inclusive: null }),
    ).toMatchObject({
      ok: false,
      needsNumber: true,
    });
    expect(
      validateTax({ mode: "later", name: "", taxPercent: "", servicePercent: "", inclusive: null }).ok,
    ).toBe(true);
    expect(
      validateTax({ mode: "yes", name: "", taxPercent: "abc", servicePercent: "", inclusive: null }).errors,
    ).toEqual({
      taxPercent: true,
    });
  });

  test("typed numbers become basis points; untouched fields stay out", () => {
    const current = cur();
    const a: SetupAnswers = {
      ...emptyAnswers(current, "kafe"),
      tax: { mode: "yes", name: "PB1", taxPercent: "7,5", servicePercent: "", inclusive: true },
    };
    expect(buildPlan(a, current).items.find((i) => i.kind === "tax_fee")).toMatchObject({
      patch: { tax_rate_bp: 750, tax_name: "PB1", tax_inclusive: true },
    });
  });

  test("a typed zero is a value; the same value as now is no change", () => {
    const current = cur({ taxRateBp: 500, taxName: "Pajak" });
    const a: SetupAnswers = {
      ...emptyAnswers(current, "kafe"),
      tax: { mode: "yes", name: "Pajak", taxPercent: "5", servicePercent: "0", inclusive: null },
    };
    const only = buildPlan(a, current).items.find((i) => i.kind === "tax_fee");
    expect(only).toBeUndefined();
  });

  test("mode no or later writes nothing even with text left in the fields", () => {
    const current = cur();
    for (const mode of ["no", "later"] as const) {
      const a: SetupAnswers = {
        ...emptyAnswers(current, "kafe"),
        tax: { mode, name: "X", taxPercent: "9", servicePercent: "3", inclusive: true },
      };
      expect(buildPlan(a, current).items.some((i) => i.kind === "tax_fee")).toBe(false);
    }
  });

  test("skipping the payments step writes nothing for it", () => {
    const current = cur();
    const a: SetupAnswers = {
      ...emptyAnswers(current, "kafe"),
      skipped: ["payments"],
      payments: { cash: true, card: true },
      tax: { mode: "yes", name: "", taxPercent: "9", servicePercent: "", inclusive: null },
    };
    const kindsOut = kinds(buildPlan(a, current).items);
    expect(kindsOut).not.toContain("payment_method");
    expect(kindsOut).not.toContain("tax_fee");
  });

  test("service charge scope follows selling, only once and only with a typed charge", () => {
    const current = cur();
    const a: SetupAnswers = {
      ...emptyAnswers(current, "kafe"),
      selling: ["dine_in", "takeaway", "delivery_apps"],
      tax: { mode: "yes", name: "", taxPercent: "", servicePercent: "5", inclusive: null },
    };
    expect(buildPlan(a, current).items.find((i) => i.kind === "cashier_setting")).toMatchObject({
      patch: { order_types_enabled: true, service_order_types: ["dine_in", "takeaway", "delivery"] },
    });
    const set = cur({ serviceOrderTypes: ["dine_in"] });
    const patch = buildPlan(a, set).items.find((i) => i.kind === "cashier_setting");
    expect(patch && "patch" in patch ? patch.patch.service_order_types : "x").toBeUndefined();
  });
});

describe("categories", () => {
  test("existing names are skipped without regard to case, edits and removals are honoured", () => {
    const current = cur({ categories: ["kopi", "MAKANAN"] });
    const a = emptyAnswers(current, "kafe");
    const names = (p: SetupAnswers) =>
      buildPlan(p, current)
        .items.filter((i) => i.kind === "category")
        .map((i) => (i.kind === "category" ? i.name : ""));
    expect(names(a)).toEqual(["Non-kopi", "Camilan"]);
    expect(
      names({
        ...a,
        categories: [
          { name: "  Roti  bakar ", enabled: true },
          { name: "roti bakar", enabled: true },
          { name: "Teh", enabled: false },
          { name: " ", enabled: true },
        ],
      }),
    ).toEqual(["Roti bakar"]);
  });

  test("shop kinds without starter names give no category item", () => {
    const current = cur();
    expect(buildPlan(emptyAnswers(current, "toko_online"), current).items).toEqual([]);
  });
});

describe("staff", () => {
  test("cashiers made in step 5 are listed as already created, without a PIN", () => {
    const current = cur();
    const a: SetupAnswers = {
      ...emptyAnswers(current, "toko_online"),
      staff: { mode: "team", created: [{ id: "0190-aaaa", name: "Sari" }] },
    };
    const item = buildPlan(a, current).items.find((i) => i.kind === "staff");
    expect(item).toEqual({
      id: "staff:0190-aaaa",
      group: "staff",
      kind: "staff",
      staffId: "0190-aaaa",
      name: "Sari",
      alreadyCreated: true,
    });
    expect(JSON.stringify(item)).not.toMatch(/pin/i);
  });

  test("answers hold no PIN field", () => {
    expect(JSON.stringify(emptyAnswers(cur(), "kafe"))).not.toMatch(/pin|password/i);
  });
});

describe("normalizeSlug", () => {
  test("ascii, dashes, limit", () => {
    expect(normalizeSlug("Warung Bu Éka & Anak!")).toBe("warung-bu-eka-anak");
    expect(normalizeSlug("  --  ")).toBe("");
    expect(normalizeSlug("a".repeat(60)).length).toBe(40);
  });
});

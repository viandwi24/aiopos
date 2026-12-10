import { describe, expect, test } from "bun:test";
import { readdir } from "node:fs/promises";
import type { PlanItem, SetupPlan } from "../types-plan.js";
import { applyPlan } from "./executor.js";
import { createCashier } from "./items/staff.js";
import type { ApplyApi, ApplyResult } from "./types.js";

const good: ApplyResult<never> = { ok: true, data: {} as never };
const bad = (status: number, code: string): ApplyResult<never> => ({ ok: false, problem: { status, code } });

interface Fake extends ApplyApi {
  calls: string[];
  bodies: unknown[];
  failOn: Map<string, ApplyResult<never>>;
  tables: string[];
  categories: string[];
  priceTypes: string[];
  storefront: Record<string, unknown>;
}

function fake(): Fake {
  const f: Fake = {
    calls: [],
    bodies: [],
    failOn: new Map(),
    tables: [],
    categories: [],
    priceTypes: [],
    storefront: { slug: "lama", store_name: "Toko", outlet_id: "o1", pay_transfer: true },
    async setPreset(p) {
      return rec("setPreset", p);
    },
    async patchSettings(p) {
      return rec("patchSettings", p);
    },
    async setPaymentMethod(c, e) {
      return rec("setPaymentMethod", { c, e });
    },
    async enableModule(k) {
      return rec(`enable:${k}`, k);
    },
    async outlets() {
      f.calls.push("outlets");
      return { ok: true, data: [{ id: "o1" }, { id: "o2" }] };
    },
    async tableNames() {
      return { ok: true, data: f.tables };
    },
    async createTables(o, items) {
      f.tables.push(...items.map((i) => i.name));
      return rec("createTables", { o, items });
    },
    async createDefaultChannels() {
      return rec("channels", null);
    },
    async priceTypeNames() {
      return { ok: true, data: f.priceTypes };
    },
    async createPriceType(b) {
      f.priceTypes.push(b.name);
      return rec("priceType", b);
    },
    async categoryNames() {
      return { ok: true, data: f.categories };
    },
    async createCategory(id, name) {
      f.categories.push(name);
      return rec("category", { id, name });
    },
    async createStaff(b) {
      return rec("staff", b) as never;
    },
    async storefrontSettings() {
      return { ok: true, data: { ...f.storefront } };
    },
    async saveStorefrontSettings(b) {
      return rec("saveStorefront", b);
    },
  };
  function rec(name: string, body: unknown): ApplyResult<never> {
    f.calls.push(name);
    f.bodies.push(body);
    return f.failOn.get(name) ?? good;
  }
  return f;
}

const plan = (items: PlanItem[]): SetupPlan => ({ items, modulesToEnable: [] });
const enable = (moduleKey: string, pulledBy: string[] = []): PlanItem => ({
  id: `module:${moduleKey}`,
  group: "modules",
  kind: "module_enable",
  moduleKey,
  pulledBy,
});
const input = (moduleKey: string, op: string, values: Record<string, never>): PlanItem => ({
  id: `input:${moduleKey}:${op}`,
  group: "modules",
  kind: "module_input",
  moduleKey,
  op,
  values: values as never,
});

describe("applyPlan", () => {
  test("runs items in plan order and reports each result", async () => {
    const api = fake();
    const seen: string[] = [];
    const items: PlanItem[] = [
      { id: "preset", group: "cashier", kind: "preset", preset: "fnb" },
      { id: "pm:qris", group: "payments", kind: "payment_method", code: "qris", active: true },
      enable("fnb.tables"),
    ];
    const res = await applyPlan(plan(items), { api, onItem: (r) => seen.push(r.id) });
    expect(res.map((r) => r.status)).toEqual(["ok", "ok", "ok"]);
    expect(seen).toEqual(["preset", "pm:qris", "module:fnb.tables"]);
    expect(api.calls).toEqual(["setPreset", "setPaymentMethod", "enable:fnb.tables"]);
  });

  test("one failure does not stop the others; code is the server code", async () => {
    const api = fake();
    api.failOn.set("setPaymentMethod", bad(409, "payment_method_locked"));
    const res = await applyPlan(
      plan([
        { id: "pm", group: "payments", kind: "payment_method", code: "card", active: true },
        { id: "c:kopi", group: "starter", kind: "category", name: "Kopi" },
      ]),
      { api },
    );
    expect(res).toEqual([
      { id: "pm", status: "failed", code: "payment_method_locked" },
      { id: "c:kopi", status: "ok" },
    ]);
  });

  test("network failure and thrown errors become codes", async () => {
    const api = fake();
    api.failOn.set("setPreset", bad(0, ""));
    api.createCategory = async () => {
      throw new Error("boom pin 123456");
    };
    const res = await applyPlan(
      plan([
        { id: "p", group: "cashier", kind: "preset", preset: "retail" },
        { id: "c", group: "starter", kind: "category", name: "X" },
      ]),
      { api },
    );
    expect(res[0]).toEqual({ id: "p", status: "failed", code: "network" });
    expect(res[1]).toEqual({ id: "c", status: "failed", code: "unexpected" });
  });

  test("only retries just the named items", async () => {
    const api = fake();
    const items: PlanItem[] = [
      { id: "a", group: "starter", kind: "category", name: "A" },
      { id: "b", group: "starter", kind: "category", name: "B" },
    ];
    const res = await applyPlan(plan(items), { api, only: ["b"] });
    expect(res.map((r) => r.id)).toEqual(["b"]);
    expect(api.categories).toEqual(["B"]);
  });

  test("modules switch on in plan order; failed prerequisite blocks dependents and inputs", async () => {
    const api = fake();
    api.failOn.set("enable:fnb.tables", bad(402, "module_payment_required"));
    const res = await applyPlan(
      plan([
        enable("fnb.tables", ["fnb.qr_order"]),
        input("fnb.tables", "fnb.tables.bulk_create", { count: 3 as never }),
        enable("fnb.qr_order"),
      ]),
      { api },
    );
    expect(res.map((r) => [r.status, r.code])).toEqual([
      ["failed", "module_payment_required"],
      ["failed", "module_not_enabled"],
      ["failed", "prerequisite_failed"],
    ]);
    expect(api.calls).toEqual(["enable:fnb.tables"]);
  });
});

describe("settings items", () => {
  test("tax_fee without a number makes no call", async () => {
    const api = fake();
    const res = await applyPlan(plan([{ id: "tax", group: "cashier", kind: "tax_fee", patch: {} }]), { api });
    expect(res[0]?.status).toBe("skipped");
    expect(api.calls).toEqual([]);
  });

  test("tax_fee sends only the owner's values and refuses out-of-range", async () => {
    const api = fake();
    const res = await applyPlan(
      plan([
        { id: "t1", group: "cashier", kind: "tax_fee", patch: { tax_rate_bp: 1100, tax_name: "PPN" } },
        { id: "t2", group: "cashier", kind: "tax_fee", patch: { service_charge_bp: 12000 } },
        { id: "t3", group: "cashier", kind: "tax_fee", patch: { tax_rate_bp: 5.5 } },
      ]),
      { api },
    );
    expect(api.bodies).toEqual([{ tax_rate_bp: 1100, tax_name: "PPN" }]);
    expect(res.map((r) => r.code)).toEqual([undefined, "invalid_rate", "invalid_rate"]);
  });

  test("cashier_setting sends only its columns", async () => {
    const api = fake();
    await applyPlan(
      plan([
        {
          id: "cs",
          group: "cashier",
          kind: "cashier_setting",
          patch: { order_types_enabled: true, service_order_types: ["dine_in"] },
        },
      ]),
      { api },
    );
    expect(api.bodies).toEqual([{ order_types_enabled: true, service_order_types: ["dine_in"] }]);
  });

  test("cash and QRIS are never switched off", async () => {
    const api = fake();
    const res = await applyPlan(
      plan([
        { id: "a", group: "payments", kind: "payment_method", code: "cash", active: false },
        { id: "b", group: "payments", kind: "payment_method", code: "qris", active: false },
      ]),
      { api },
    );
    expect(res.every((r) => r.status === "skipped")).toBe(true);
    expect(api.calls).toEqual([]);
  });
});

describe("module inputs", () => {
  test("tables 1..N, no duplicates, on re-run", async () => {
    const api = fake();
    const item = input("fnb.tables", "fnb.tables.bulk_create", { count: 4 as never });
    await applyPlan(plan([item]), { api });
    expect(api.tables).toEqual(["Meja 1", "Meja 2", "Meja 3", "Meja 4"]);
    const again = await applyPlan(plan([item]), { api });
    expect(again[0]?.status).toBe("skipped");
    expect(api.calls.filter((c) => c === "createTables")).toHaveLength(1);
    const more = await applyPlan(
      plan([input("fnb.tables", "fnb.tables.bulk_create", { count: 6 as never })]),
      { api },
    );
    expect(more[0]?.status).toBe("ok");
    expect(api.tables).toEqual(["Meja 1", "Meja 2", "Meja 3", "Meja 4", "Meja 5", "Meja 6"]);
  });

  test("table count out of range fails without a call", async () => {
    const api = fake();
    const res = await applyPlan(
      plan([input("fnb.tables", "fnb.tables.bulk_create", { count: 0 as never })]),
      { api },
    );
    expect(res[0]).toEqual({
      id: "input:fnb.tables:fnb.tables.bulk_create",
      status: "failed",
      code: "invalid_count",
    });
    expect(api.calls).toEqual([]);
  });

  test("default channels only when ticked; price types skip existing names", async () => {
    const api = fake();
    api.priceTypes = ["umum"];
    const res = await applyPlan(
      plan([
        input("sales.online_orders", "online.default_channels", { default_channels: false as never }),
        input("sales.online_orders", "online.default_channels", { default_channels: true as never }),
        input("retail.price_types", "pricetypes.create_named", { names: ["Umum", "Grosir"] as never }),
      ]),
      { api },
    );
    expect(res.map((r) => r.status)).toEqual(["skipped", "ok", "ok"]);
    expect(api.priceTypes).toEqual(["umum", "Grosir"]);
  });

  test("storefront slug merges into the whole settings object and a taken address is shown", async () => {
    const api = fake();
    const item = input("sales.storefront", "storefront.set_slug", { slug: "toko-baru" as never });
    const res = await applyPlan(plan([item]), { api });
    expect(res[0]?.status).toBe("ok");
    expect(api.bodies[0]).toEqual({ ...api.storefront, slug: "toko-baru" });
    api.failOn.set("saveStorefront", bad(409, "slug_taken"));
    const again = await applyPlan(plan([item]), { api });
    expect(again[0]).toMatchObject({ status: "failed", code: "slug_taken" });
  });
});

describe("categories", () => {
  test("existing names are skipped without regard to case", async () => {
    const api = fake();
    api.categories = ["kopi"];
    const res = await applyPlan(
      plan([
        { id: "c:kopi", group: "starter", kind: "category", name: "Kopi" },
        { id: "c:teh", group: "starter", kind: "category", name: "Teh" },
      ]),
      { api },
    );
    expect(res.map((r) => r.status)).toEqual(["skipped", "ok"]);
  });
});

describe("staff PIN", () => {
  test("goes only into the request; never returned", async () => {
    const api = fake();
    const r = await createCashier(api, { name: "  Sari  ", pin: "493817" });
    expect(JSON.stringify(api.bodies[0])).toContain("493817");
    expect(JSON.stringify(r)).not.toContain("493817");
    expect(r.ok && r.data.name).toBe("Sari");
  });

  test("a retry with the same attempt id sends the same cashier id", async () => {
    const api = fake();
    await createCashier(api, { name: "Sari", pin: "493817", id: "01900000-0000-7000-8000-000000000001" });
    const r = await createCashier(api, {
      name: "Sari",
      pin: "493817",
      id: "01900000-0000-7000-8000-000000000001",
    });
    expect((api.bodies[0] as { id: string }).id).toBe((api.bodies[1] as { id: string }).id);
    expect(r.ok && r.data.id).toBe("01900000-0000-7000-8000-000000000001");
    await createCashier(api, { name: "Sari", pin: "493817" });
    expect((api.bodies[2] as { id: string }).id).not.toBe((api.bodies[0] as { id: string }).id);
  });

  test("no apply file logs or stores anything", async () => {
    const dir = import.meta.dir;
    const files = [
      "executor.ts",
      "api.ts",
      "ids.ts",
      ...(await readdir(`${dir}/items`)).filter((f) => f.endsWith(".ts")).map((f) => `items/${f}`),
    ].filter((f) => !f.endsWith(".test.ts"));
    for (const f of files) {
      const text = await Bun.file(`${dir}/${f}`).text();
      expect(text).not.toMatch(/console\.|localStorage|sessionStorage|\.setItem\(/);
    }
  });

  test("a staff plan item runs nothing", async () => {
    const api = fake();
    const res = await applyPlan(
      plan([
        { id: "staff:1", group: "staff", kind: "staff", staffId: "1", name: "Sari", alreadyCreated: true },
      ]),
      { api },
    );
    expect(res[0]?.status).toBe("skipped");
    expect(api.calls).toEqual([]);
  });
});

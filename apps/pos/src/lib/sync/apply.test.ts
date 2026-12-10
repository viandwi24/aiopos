import { beforeEach, describe, expect, test } from "bun:test";
import type { Change, LocalStore, Row } from "@pos/sync";
import { IDBFactory } from "fake-indexeddb";
import { normalizeCatalog, type RawCategory, type RawProduct, type RawVariant } from "../cashier/catalog";
import { BillRepository } from "../cashier/openbill-repo";
import { CashierRepository, inPageLocks, META } from "../cashier/repository";
import { STAFF_TABLE, type StaffRow } from "../cashier/staff";
import { openCashierStore } from "../cashier/store";
import { applyChanges } from "./apply";

const NOW = new Date("2026-12-09T05:00:00.000Z");
const at = () => NOW;
const CAT = "0193a6f2-6000-7000-8000-000000000001";
const P1 = "0193a6f2-6000-7000-8000-000000000011";
const V1 = "0193a6f2-6000-7000-8000-000000000021";
const V2 = "0193a6f2-6000-7000-8000-000000000022";
const S1 = "0193a6f2-6000-7000-8000-000000000031";

let store: LocalStore;
beforeEach(async () => {
  store = await openCashierStore(new IDBFactory());
});

const cat = (over: object = {}): Change => ({
  seq: 1,
  entity: "category",
  entity_id: CAT,
  op: "upsert",
  data: { id: CAT, name: "Makanan", sort: 1, archived: false, ...over },
});
const prod = (variants: object[], over: object = {}): Change => ({
  seq: 2,
  entity: "product",
  entity_id: P1,
  op: "upsert",
  data: {
    id: P1,
    name: "Nasi Goreng",
    category_id: CAT,
    kind: "item",
    track_stock: false,
    tax_exempt: false,
    variants,
    modifier_group_ids: [],
    archived: false,
    ...over,
  },
});
const variant = (id: string, name: string, price: number, over: object = {}) => ({
  id,
  name,
  is_default: false,
  sku: `SKU-${name}`,
  barcode: null,
  price,
  archived: false,
  ...over,
});
const staff = (over: object = {}): Change => ({
  seq: 3,
  entity: "staff",
  entity_id: S1,
  op: "upsert",
  data: {
    id: S1,
    display_name: "Sari",
    role: "cashier",
    pin_hash: "$argon2id$v=19$m=8192,t=2,p=1$c2FsdHNhbHRzYWx0cw$aGFzaGhhc2hoYXNoaGFzaGhhc2hoYXNoaGFzaGhhc2g",
    pin_length: 4,
    pin_updated_at: "2026-12-09T03:10:00Z",
    permissions: ["order.create"],
    discount_limit_bp: 0,
    ...over,
  },
});

async function catalog() {
  return normalizeCatalog(
    await store.list<Row & RawCategory>("categories"),
    await store.list<Row & RawProduct>("products"),
    await store.list<Row & RawVariant>("product_variants"),
  );
}

describe("catalog", () => {
  test("a category and a product with variants end up in the cashier catalog", async () => {
    const r = await applyChanges(
      store,
      [cat(), prod([variant(V1, "Biasa", 25_000, { is_default: true }), variant(V2, "Pedas", 27_000)])],
      at,
    );
    expect(r).toEqual({ written: 4, skipped: 0 });
    const c = await catalog();
    expect(c.categories.map((x) => x.name)).toEqual(["Makanan"]);
    expect(c.products[0]).toMatchObject({ name: "Nasi Goreng", category_id: CAT });
    expect(c.products[0].variants.map((v) => [v.name, v.price])).toEqual([
      ["Biasa", 25_000],
      ["Pedas", 27_000],
    ]);
  });

  test("the order of the variants is the order the server sent", async () => {
    await applyChanges(
      store,
      [prod([variant(V2, "Pedas", 27_000), variant(V1, "Biasa", 25_000, { is_default: true })])],
      at,
    );
    expect((await catalog()).products[0].variants.map((v) => v.name)).toEqual(["Pedas", "Biasa"]);
  });

  test("the same change twice leaves the same rows", async () => {
    const batch = [cat(), prod([variant(V1, "Biasa", 25_000, { is_default: true })])];
    await applyChanges(store, batch, at);
    const first = await catalog();
    await applyChanges(store, batch, at);
    expect(await catalog()).toEqual(first);
    expect(await store.count("product_variants")).toBe(1);
  });

  test("an upsert that drops a variant removes it from the shelf", async () => {
    await applyChanges(
      store,
      [prod([variant(V1, "Biasa", 25_000, { is_default: true }), variant(V2, "Pedas", 27_000)])],
      at,
    );
    await applyChanges(store, [prod([variant(V1, "Biasa", 26_000, { is_default: true })])], at);
    const p = (await catalog()).products[0];
    expect(p.variants.map((v) => [v.name, v.price])).toEqual([["Biasa", 26_000]]);
  });

  test("an archived variant inside an upsert is not sold", async () => {
    await applyChanges(
      store,
      [
        prod([
          variant(V1, "Biasa", 25_000, { is_default: true }),
          variant(V2, "Pedas", 27_000, { archived: true }),
        ]),
      ],
      at,
    );
    expect((await catalog()).products[0].variants.map((v) => v.name)).toEqual(["Biasa"]);
  });

  test("the same product twice in one batch: the later one wins, including its variants", async () => {
    await applyChanges(
      store,
      [
        prod([variant(V1, "Biasa", 25_000, { is_default: true }), variant(V2, "Pedas", 27_000)]),
        prod([variant(V1, "Biasa", 30_000, { is_default: true })]),
      ],
      at,
    );
    expect((await catalog()).products[0].variants.map((v) => [v.name, v.price])).toEqual([["Biasa", 30_000]]);
  });

  test("archive hides a product and a category but keeps the rows", async () => {
    await applyChanges(store, [cat(), prod([variant(V1, "Biasa", 25_000, { is_default: true })])], at);
    await applyChanges(
      store,
      [
        { seq: 5, entity: "product", entity_id: P1, op: "archive" },
        { seq: 6, entity: "category", entity_id: CAT, op: "archive" },
      ],
      at,
    );
    const c = await catalog();
    expect(c.products).toEqual([]);
    expect(c.categories).toEqual([]);
    expect(await store.count("products")).toBe(1);
    expect((await store.get("products", P1))?.archived_at).toBe(NOW.toISOString());
  });

  test("an upsert brings an archived product back", async () => {
    await applyChanges(store, [{ seq: 5, entity: "product", entity_id: P1, op: "archive" }], at);
    await applyChanges(store, [prod([variant(V1, "Biasa", 25_000, { is_default: true })])], at);
    expect((await catalog()).products.length).toBe(1);
  });

  test("a product flagged archived in its data is hidden too", async () => {
    await applyChanges(store, [prod([variant(V1, "Biasa", 25_000)], { archived: true })], at);
    expect((await catalog()).products).toEqual([]);
  });
});

describe("staff", () => {
  test("a staff upsert is stored with what the PIN screen needs", async () => {
    await applyChanges(store, [staff()], at);
    const row = await store.get<StaffRow>(STAFF_TABLE, S1);
    expect(row).toMatchObject({ display_name: "Sari", role: "cashier", pin_length: 4, archived_at: null });
    expect(row?.pin_hash.startsWith("$argon2id$")).toBe(true);
  });

  test("a new PIN replaces the hash", async () => {
    await applyChanges(store, [staff()], at);
    await applyChanges(
      store,
      [staff({ pin_hash: "$argon2id$v=19$m=8192,t=2,p=1$bmV3c2FsdG5ld3NhbHQ$bmV3aGFzaA", pin_length: 6 })],
      at,
    );
    const row = await store.get<StaffRow>(STAFF_TABLE, S1);
    expect(row?.pin_length).toBe(6);
    expect(row?.pin_hash).toContain("bmV3c2FsdG5ld3NhbHQ");
  });

  test("archive blanks the hash, so the PIN is refused, and keeps the name", async () => {
    await applyChanges(store, [staff()], at);
    await applyChanges(store, [{ seq: 9, entity: "staff", entity_id: S1, op: "archive" }], at);
    const row = await store.get<StaffRow>(STAFF_TABLE, S1);
    expect(row).toMatchObject({ pin_hash: "", display_name: "Sari", archived_at: NOW.toISOString() });
  });

  test("archive for a person never seen is harmless", async () => {
    const r = await applyChanges(store, [{ seq: 9, entity: "staff", entity_id: S1, op: "archive" }], at);
    expect(r.skipped).toBe(0);
    expect((await store.get<StaffRow>(STAFF_TABLE, S1))?.pin_hash).toBe("");
  });

  test("a row without a hash or with a bad PIN length is skipped", async () => {
    const r = await applyChanges(
      store,
      [staff({ pin_hash: "" }), staff({ pin_length: 9 }), staff({ display_name: "" })],
      at,
    );
    expect(r).toEqual({ written: 0, skipped: 3 });
  });
});

const BIZ = "0193a6f2-6000-7000-8000-000000000041";
/** The "settings" entity as the server sends it (apps/api platform.DeviceSettings). */
const settings = (over: object = {}): Change => ({
  seq: 4,
  entity: "settings",
  entity_id: BIZ,
  op: "upsert",
  data: {
    id: BIZ,
    timezone: "Asia/Jakarta",
    currency: "IDR",
    tax_rate_bp: 1100,
    tax_inclusive: false,
    tax_includes_service: false,
    service_charge_bp: 500,
    service_order_types: ["dine_in", "takeaway"],
    rounding_mode: "down",
    rounding_unit: 100,
    order_types_enabled: true,
    shift_required: true,
    blind_close: true,
    auto_lock_minutes: 10,
    receipt: {
      business_name: "Kopi Senja",
      outlet_name: "Senja Pusat",
      address: null,
      footer: "Terima kasih",
      auto_print: true,
    },
    ...over,
  },
});

describe("settings", () => {
  test("the settings entity reaches what the cashier reads (#142)", async () => {
    const repo = new CashierRepository(store);
    expect(await repo.settings()).toBeNull();
    const r = await applyChanges(store, [settings()], at);
    expect(r).toEqual({ written: 1, skipped: 0 });
    expect(await repo.settings()).toMatchObject({
      tax_rate_bp: 1100,
      tax_inclusive: false,
      service_charge_bp: 500,
      service_order_types: ["dine_in", "takeaway"],
      rounding_mode: "down",
      rounding_unit: 100,
      timezone: "Asia/Jakarta",
      shift_required: true,
      receipt: {
        business_name: "Kopi Senja",
        outlet_name: "Senja Pusat",
        footer: "Terima kasih",
        auto_print: true,
      },
    });
  });

  test("a later change replaces it; the same change twice is the same settings", async () => {
    const repo = new CashierRepository(store);
    await applyChanges(store, [settings(), settings()], at);
    await applyChanges(store, [settings({ tax_rate_bp: 0 })], at);
    expect((await repo.settings())?.tax_rate_bp).toBe(0);
  });

  test("a broken record is skipped and the old settings stay (never a silent default)", async () => {
    const repo = new CashierRepository(store);
    await applyChanges(store, [settings()], at);
    for (const bad of [
      { tax_rate_bp: "11%" },
      { tax_rate_bp: -1 },
      { rounding_mode: "round" },
      { rounding_unit: 0 },
      { extra_taxes: [{ name: "PB1", rate_bp: "x" }] },
      { fees: [{ name: "Kemasan", kind: "amount", value: -5 }] },
    ]) {
      const r = await applyChanges(store, [settings(bad)], at);
      expect(r).toEqual({ written: 0, skipped: 1 });
    }
    expect((await repo.settings())?.tax_rate_bp).toBe(1100);
    expect(await store.getMeta(META.settings)).toBeDefined();
  });
});

describe("tolerance", () => {
  test("unknown entities and broken rows are skipped; good rows in the same page still land", async () => {
    const r = await applyChanges(
      store,
      [
        { seq: 1, entity: "modifier_group", entity_id: P1, op: "upsert", data: { id: P1 } },
        { seq: 2, entity: "product", entity_id: P1, op: "upsert", data: { name: "x" } },
        { seq: 3, entity: "category" },
        cat(),
        prod([variant(V1, "Rusak", -5), variant(V2, "Baik", 1_000, { is_default: true })]),
      ],
      at,
    );
    expect(r.skipped).toBe(4);
    const c = await catalog();
    expect(c.categories.length).toBe(1);
    expect(c.products[0].variants.map((v) => v.name)).toEqual(["Baik"]);
  });

  test("an empty page writes nothing", async () => {
    expect(await applyChanges(store, [], at)).toEqual({ written: 0, skipped: 0 });
  });
});

describe("open bills (CORE-14)", () => {
  const BILL = "0193a6f2-6000-7000-8000-000000000041";
  const bill = (op: "upsert" | "archive", data?: Record<string, unknown>): Change => ({
    seq: 9,
    entity: "open_order",
    entity_id: BILL,
    op,
    data,
  });
  const data = {
    id: BILL,
    number: "KMG-K2-261209-0001",
    label: "Meja 7",
    status: "open",
    tax_rate_bp: 0,
    service_charge_bp: 0,
    rounding_mode: "none",
    rounding_unit: 1,
    lines: [{ id: "l1", variant_id: V1, product_name: "Kopi", qty: 1, unit_price: 18_000 }],
    payments: [],
    total: 18_000,
    version: 1,
  };

  test("an upsert is kept as the server sent it; an archive takes it off the list", async () => {
    await applyChanges(store, [bill("upsert", data)], at);
    const bills = new BillRepository(store, inPageLocks());
    expect((await bills.views()).map((b) => b.label)).toEqual(["Meja 7"]);
    await applyChanges(store, [bill("archive")], at);
    expect(await bills.views()).toEqual([]);
  });

  test("a bill without rates is skipped, not guessed", async () => {
    const r = await applyChanges(store, [bill("upsert", { ...data, tax_rate_bp: null })], at);
    expect(r).toEqual({ written: 0, skipped: 1 });
  });
});

describe("ready-made discounts (PAR-02)", () => {
  const PR1 = "0193a6f2-6000-7000-8000-0000000000a1";
  const PR2 = "0193a6f2-6000-7000-8000-0000000000a2";
  const preset = (id: string, op: Change["op"], data: Record<string, unknown> | undefined): Change => ({
    seq: 1,
    entity: "discount_preset",
    entity_id: id,
    op,
    data,
  });
  const member = { id: PR1, name: "Member 10%", kind: "percent", value: 1000, scope: "both", sort: 0 };
  const cut = { id: PR2, name: "Potongan Rp5.000", kind: "amount", value: 5000, scope: "order", sort: 1 };

  test("PAR-02 presets reach the cashier by sort; before any sync there are none", async () => {
    const repo = new CashierRepository(store, inPageLocks());
    expect(await repo.discountPresets()).toEqual([]);
    const r = await applyChanges(store, [preset(PR2, "upsert", cut), preset(PR1, "upsert", member)], at);
    expect(r).toEqual({ written: 2, skipped: 0 });
    expect((await repo.discountPresets()).map((p) => [p.name, p.kind, p.value, p.scope])).toEqual([
      ["Member 10%", "percent", 1000, "both"],
      ["Potongan Rp5.000", "amount", 5000, "order"],
    ]);
  });

  test("PAR-02 an archive (switched off or archived) takes it off the list; the same change twice is the same rows", async () => {
    const repo = new CashierRepository(store, inPageLocks());
    await applyChanges(store, [preset(PR1, "upsert", member), preset(PR1, "upsert", member)], at);
    expect(await repo.discountPresets()).toHaveLength(1);
    await applyChanges(store, [preset(PR1, "archive", undefined)], at);
    expect(await repo.discountPresets()).toEqual([]);
    // Switched on again later: it comes back.
    await applyChanges(store, [preset(PR1, "upsert", member)], at);
    expect(await repo.discountPresets()).toHaveLength(1);
  });

  test("PAR-02 a broken preset is skipped, never guessed", async () => {
    const r = await applyChanges(
      store,
      [
        preset(PR1, "upsert", { ...member, value: 10_001 }),
        preset(PR1, "upsert", { ...member, kind: "bogus" }),
        preset(PR1, "upsert", { ...member, scope: "x" }),
        preset(PR1, "upsert", { ...member, name: "" }),
        preset(PR1, "upsert", { ...cut, value: 0 }),
      ],
      at,
    );
    expect(r).toEqual({ written: 0, skipped: 5 });
  });
});

import { afterEach, describe, expect, test } from "bun:test";
import { IDBFactory } from "fake-indexeddb";
import { activeLines, type Deps, lineStockQty, totals } from "../../cashier/cart";
import { CashierEngine } from "../../cashier/engine";
import { CASHIER, IDENTITY } from "../../cashier/fixtures";
import { registerPriceHook } from "../../cashier/price-hooks";
import { CashierRepository, inPageLocks, META } from "../../cashier/repository";
import { saleMutations } from "../../cashier/sale-hooks";
import { openCashierStore } from "../../cashier/store";
import { registry } from "../index";
import "./hook";
import { readVariantUnits, UNITS_KEY } from "./rows";
import { clearUnits, setUnits } from "./state";

let seq = 0;
const deps: Deps = {
  id: () => `0193a6f2-6000-7000-8000-${String(++seq).padStart(12, "0")}`,
  now: () => new Date("2026-12-09T03:00:00.000Z"),
};

const DUS = "0193a6f2-7000-7000-8000-000000000001";
const entity = {
  base_unit: "pcs",
  base_tiers: [{ min_qty_milli: 12_000, price: 9_000 }],
  units: [
    {
      id: DUS,
      name: "Dus",
      factor_milli: 12_000,
      price: 100_000,
      barcode: "8990001",
      tiers: [{ min_qty_milli: 3_000, price: 95_000 }],
    },
  ],
};

async function boot() {
  const store = await openCashierStore(new IDBFactory());
  await store.setMeta(META.device, IDENTITY);
  await store.setMeta(META.settings, { tax_rate_bp: 0, shift_required: false });
  await store.setMeta(META.session, CASHIER);
  await store.write({
    puts: [
      { table: "products", row: { id: "p1", name: "Mie Instan", category_id: null, kind: "item" } },
      {
        table: "product_variants",
        row: {
          id: "v1",
          product_id: "p1",
          name: "Std",
          sku: "M",
          barcode: null,
          price: 10_000,
          is_default: true,
        },
      },
    ],
  });
  const locks = inPageLocks();
  const engine = new CashierEngine(new CashierRepository(store, locks), deps, {}, null);
  await engine.init();
  return engine;
}

const lines = (e: CashierEngine) =>
  activeLines(e.snapshot().cart as NonNullable<ReturnType<CashierEngine["snapshot"]>["cart"]>);

afterEach(() => {
  registry.setActive([]);
  clearUnits();
});

describe("retail.units off: the cashier is unchanged", () => {
  test("a tap adds the product at once, with no unit and no extra mutation", async () => {
    setUnits([readVariantUnits("v1", entity) as NonNullable<ReturnType<typeof readVariantUnits>>]);
    const e = await boot();
    expect(e.tap("p1")).toBe("added");
    const [l] = lines(e);
    expect(l?.unit).toBeUndefined();
    expect(l?.unit_price).toBe(10_000);
    expect(saleMutations(e.snapshot().cart as never)).toEqual([]);
  });
});

describe("retail.units on", () => {
  const on = () => {
    registry.setActive([UNITS_KEY]);
    setUnits([readVariantUnits("v1", entity) as NonNullable<ReturnType<typeof readVariantUnits>>]);
  };

  test("a tap opens the unit picker; a dus is priced by its own price and tier, stock is in pcs", async () => {
    on();
    const e = await boot();
    expect(e.tap("p1")).toBe("choose_unit");
    expect(e.snapshot().unitPick).toEqual({ productId: "p1", variantId: "v1" });
    e.addWithUnit("p1", "v1", DUS);
    expect(e.snapshot().unitPick).toBeNull();
    const [l] = lines(e);
    expect(l?.variant_name).toBe("Dus");
    expect(l?.unit_price).toBe(100_000);
    e.setQty(l?.id as string, 2_000);
    expect(lineStockQty(lines(e)[0] as never)).toBe(24_000); // 2 dus of 12
    expect(totals(e.snapshot().cart as never).subtotal).toBe(200_000);
    e.setQty(l?.id as string, 3_000); // the tier starts at 3 dus
    expect(lines(e)[0]?.unit_price).toBe(95_000);
    e.setQty(l?.id as string, 2_000);
    expect(lines(e)[0]?.unit_price).toBe(100_000);
  });

  test("the base unit takes the wholesale tier at its edge and the same unit merges", async () => {
    on();
    const e = await boot();
    e.addWithUnit("p1", "v1", null);
    e.addWithUnit("p1", "v1", null);
    expect(lines(e)).toHaveLength(1);
    const id = lines(e)[0]?.id as string;
    expect(lines(e)[0]?.variant_name).toBe(""); // the base unit is not named on the line
    e.setQty(id, 11_000);
    expect(lines(e)[0]?.unit_price).toBe(10_000);
    e.setQty(id, 12_000);
    expect(lines(e)[0]?.unit_price).toBe(9_000);
    e.addWithUnit("p1", "v1", DUS);
    expect(lines(e)).toHaveLength(2); // another unit is another line
  });

  test("the sale carries one extra mutation naming the units; a scanned dus barcode adds a dus", async () => {
    on();
    const e = await boot();
    expect(e.scan("8990001")).toBe("added");
    const cart = e.snapshot().cart as NonNullable<ReturnType<CashierEngine["snapshot"]>["cart"]>;
    expect(saleMutations(cart)).toEqual([
      {
        type: "retail.units.lines",
        payload: {
          order_id: cart.id,
          lines: [{ line_id: lines(e)[0]?.id, unit_id: DUS, unit_name: "Dus", unit_factor_milli: 12_000 }],
        },
      },
    ]);
  });

  test("a price-type customer (variant price hook) reprices base lines but not a line in an extra unit", async () => {
    on();
    const off = registerPriceHook((_cart, variantId) => (variantId === "v1" ? 7_000 : null));
    try {
      const e = await boot();
      e.addWithUnit("p1", "v1", null);
      e.addWithUnit("p1", "v1", DUS);
      e.reprice();
      const [base, dus] = lines(e);
      expect(base?.unit_price).toBe(7_000);
      expect(dus?.unit_price).toBe(100_000);
      expect(dus?.base_price).toBe(100_000);
    } finally {
      off();
    }
  });
});

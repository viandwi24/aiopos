import { beforeEach, describe, expect, test } from "bun:test";
import type { Change, LocalStore } from "@pos/sync";
import { IDBFactory } from "fake-indexeddb";
import { CUSTOMERS_TABLE, openKasbon, RECEIVABLES_TABLE, readCustomers } from "../cashier/customers";
import { CashierRepository, META } from "../cashier/repository";
import { openCashierStore } from "../cashier/store";
import { applyChanges } from "./apply";

const NOW = new Date("2026-12-09T05:00:00.000Z");
const at = () => NOW;
const C1 = "0193a6f2-6000-7000-8000-000000000051";
const K1 = "0193a6f2-6000-7000-8000-000000000061";

let store: LocalStore;
beforeEach(async () => {
  store = await openCashierStore(new IDBFactory());
});

const customer = (over: object = {}, op: Change["op"] = "upsert"): Change => ({
  seq: 1,
  entity: "customer",
  entity_id: C1,
  op,
  data: {
    id: C1,
    name: "Bu Rina",
    phone: "081234567890",
    note: null,
    receivable_limit: 100_000,
    updated_at: "x",
    ...over,
  },
});

const receivable = (over: object = {}, op: Change["op"] = "upsert"): Change => ({
  seq: 2,
  entity: "receivable",
  entity_id: K1,
  op,
  data: {
    id: K1,
    customer_id: C1,
    order_id: "0193a6f2-6000-7000-8000-000000000071",
    order_number: "KMG-K1-261201-0001",
    outlet_id: "0193a6f2-6000-7000-8000-000000000081",
    amount: 66_600,
    paid_amount: 6_600,
    outstanding: 60_000,
    due_date: "2026-12-12",
    created_at: "2026-12-01T03:00:00Z",
    ...over,
  },
});

describe("customers and kasbon from sync (CORE-30, CORE-20)", () => {
  test("customer and receivable land in their tables; archive takes them off the screen", async () => {
    expect(await applyChanges(store, [customer(), receivable()], at)).toEqual({ written: 2, skipped: 0 });
    expect(readCustomers(await store.list(CUSTOMERS_TABLE))).toEqual([
      { id: C1, name: "Bu Rina", phone: "081234567890", note: null, receivable_limit: 100_000 },
    ]);
    expect(openKasbon(await store.list(RECEIVABLES_TABLE), []).map((k) => [k.id, k.outstanding])).toEqual([
      [K1, 60_000],
    ]);
    await applyChanges(store, [customer({}, "archive"), receivable({}, "archive")], at);
    expect(readCustomers(await store.list(CUSTOMERS_TABLE))).toEqual([]);
    expect(openKasbon(await store.list(RECEIVABLES_TABLE), [])).toEqual([]);
  });

  test("no limit stays null; broken rows are skipped", async () => {
    await applyChanges(store, [customer({ receivable_limit: null })], at);
    expect(readCustomers(await store.list(CUSTOMERS_TABLE))[0].receivable_limit).toBeNull();
    expect(await applyChanges(store, [customer({ name: "" }), receivable({ due_date: null })], at)).toEqual({
      written: 0,
      skipped: 2,
    });
  });

  test("the receipt settings (show logo, address, cashier, QR) reach the cashier", async () => {
    const settings: Change = {
      seq: 3,
      entity: "settings",
      entity_id: C1,
      op: "upsert",
      data: {
        tax_rate_bp: 0,
        service_charge_bp: 0,
        rounding_mode: "none",
        rounding_unit: 1,
        receipt: {
          business_name: "Kopi Senja",
          footer: "Sampai jumpa",
          auto_print: false,
          show_logo: true,
          show_address: false,
          show_cashier: false,
          show_qr: true,
        },
      },
    };
    await applyChanges(store, [settings], at);
    expect((await new CashierRepository(store).settings())?.receipt).toEqual({
      business_name: "Kopi Senja",
      footer: "Sampai jumpa",
      auto_print: false,
      show_logo: true,
      show_address: false,
      show_cashier: false,
      show_qr: true,
    });
    expect(await store.getMeta(META.settings)).toBeTruthy();
  });
});

import { beforeEach, describe, expect, test } from "bun:test";
import type { Change, LocalStore } from "@pos/sync";
import { ModuleRegistry } from "@pos/ui/modules";
import { IDBFactory } from "fake-indexeddb";
import { openCashierStore } from "../../cashier/store";
import { applyChanges } from "../../sync/apply";
import { activeModuleIds, MODULES_TABLE, syncRegistry } from "../active";
import { kitchenModule } from "./index.js";
import { STATIONS_TABLE, TICKETS_TABLE, type TicketRow } from "./rows.js";

const NOW = new Date("2026-12-09T05:00:00.000Z");
const T1 = "0193a6f2-6000-7000-8000-0000000000a1";
const S1 = "0193a6f2-6000-7000-8000-0000000000b1";
const M1 = "0193a6f2-6000-7000-8000-0000000000c1";

let store: LocalStore;
beforeEach(async () => {
  store = await openCashierStore(new IDBFactory());
});

const ticketChange = (op: Change["op"] = "upsert", over: object = {}): Change => ({
  seq: 1,
  entity: "fnb_kitchen_ticket",
  entity_id: T1,
  op,
  data: {
    id: T1,
    station_id: S1,
    order_id: "0193a6f2-6000-7000-8000-0000000000d1",
    order_number: "KMG-0001",
    label: "Meja 7",
    order_type: "dine_in",
    status: "new",
    resend: false,
    created_at: "2026-12-09T04:55:00Z",
    ready_at: null,
    lines: [{ order_line_id: "l1", name: "Nasi goreng", qty: "2.000", note: "", options: "" }],
    ...over,
  },
});

describe("kitchen entities from the pull", () => {
  test("a ticket and a station land in their tables; a done ticket becomes an archived row", async () => {
    const station: Change = {
      seq: 2,
      entity: "fnb_kitchen_station",
      entity_id: S1,
      op: "upsert",
      data: {
        id: S1,
        name: "Dapur",
        printer_name: "",
        auto_print: true,
        late_after_min: 10,
        is_default: true,
        sort: 1,
        category_ids: [],
      },
    };
    const res = await applyChanges(store, [ticketChange(), station], () => NOW);
    expect(res).toEqual({ written: 2, skipped: 0 });
    const t = await store.get<TicketRow>(TICKETS_TABLE, T1);
    expect(t?.status).toBe("new");
    expect(t?.lines[0]?.qty).toBe("2.000");
    expect((await store.get(STATIONS_TABLE, S1))?.auto_print).toBe(true);

    await applyChanges(store, [{ ...ticketChange("archive"), data: undefined }], () => NOW);
    const done = await store.get<TicketRow>(TICKETS_TABLE, T1);
    expect(done?.archived_at).toBe(NOW.toISOString());
    expect(done?.label).toBe("Meja 7"); // the row stays, only marked
  });

  test("applying the same change twice leaves the same row", async () => {
    await applyChanges(store, [ticketChange()], () => NOW);
    await applyChanges(store, [ticketChange()], () => NOW);
    expect(await store.count(TICKETS_TABLE)).toBe(1);
  });

  test("a malformed ticket is skipped and counted", async () => {
    const res = await applyChanges(
      store,
      [ticketChange("upsert", { status: "gone" }), ticketChange("upsert", { lines: "x" })],
      () => NOW,
    );
    expect(res).toEqual({ written: 0, skipped: 2 });
  });
});

describe("module switch from the pull", () => {
  const moduleChange = (op: Change["op"], trial: string | null = null): Change => ({
    seq: 3,
    entity: "business_module",
    entity_id: M1,
    op,
    data: op === "archive" ? undefined : { id: M1, key: "fnb.kitchen", trial_ends_at: trial },
  });

  test("an active module shows its slots, a module switched off does not", async () => {
    const registry = new ModuleRegistry([kitchenModule]);
    await applyChanges(store, [moduleChange("upsert")], () => NOW);
    await syncRegistry(store, registry, () => NOW);
    expect(registry.isActive("fnb.kitchen")).toBe(true);
    expect(registry.entries("cashier.nav")).toHaveLength(1);

    await applyChanges(store, [moduleChange("archive")], () => NOW);
    await syncRegistry(store, registry, () => NOW);
    expect(registry.isActive("fnb.kitchen")).toBe(false);
    expect(registry.entries("cashier.nav")).toEqual([]);
  });

  test("a trial that ended on the device clock is off without waiting for a sync", async () => {
    await applyChanges(store, [moduleChange("upsert", "2026-12-09T04:00:00Z")], () => NOW);
    expect(activeModuleIds(await store.list(MODULES_TABLE), NOW)).toEqual([]);
    expect(activeModuleIds(await store.list(MODULES_TABLE), new Date("2026-12-09T03:00:00Z"))).toEqual([
      "fnb.kitchen",
    ]);
  });
});

import { beforeEach, describe, expect, test } from "bun:test";
import type { Change, LocalStore } from "@pos/sync";
import { ModuleRegistry } from "@pos/ui/modules";
import { IDBFactory } from "fake-indexeddb";
import type { ModuleHost } from "../../cashier/module-host.svelte";
import { META } from "../../cashier/repository";
import { openCashierStore } from "../../cashier/store";
import { applyChanges } from "../../sync/apply";
import { MODULES_TABLE, syncRegistry } from "../active";
import { MODULE_TABLES } from "../module-tables";
import { CLOCK, clock } from "./actions.js";
import { attendanceModule } from "./index.js";
import { distanceM, measure, outletPoint } from "./location.js";
import { ATTENDANCE_KEY, SETTINGS_TABLE, type SettingsRow, STATUS_TABLE, type StatusRow } from "./rows.js";
import { actionsFor, breaksEnabled, clockText, presentNow, statusAfter } from "./view.js";

const NOW = new Date("2026-12-09T05:00:00.000Z");
const M1 = "0193a6f2-6000-7000-8000-0000000000c1";
const M2 = "0193a6f2-6000-7000-8000-0000000000c2";
const BIZ = "0193a6f2-6000-7000-8000-0000000000b1";

let store: LocalStore;
let kicks = 0;
let host: ModuleHost;

beforeEach(async () => {
  store = await openCashierStore(new IDBFactory());
  kicks = 0;
  await store.setMeta(META.session, { membership_id: M1, display_name: "Sari" });
  host = {
    store,
    state: () => ({}) as never,
    syncTick: () => 0,
    session: async () => store.getMeta(META.session),
    openBill: async () => "ok",
    kick: () => {
      kicks++;
    },
  };
});

const status = (over: object = {}): Change => ({
  seq: 1,
  entity: "staff_attendance_status",
  entity_id: M1,
  op: "upsert",
  data: {
    id: M1,
    name: "Sari",
    status: "in",
    since: "2026-12-09T01:03:00Z",
    shift_start: "08:00",
    shift_end: "16:00",
    ...over,
  },
});

describe("attendance entities from the pull", () => {
  test("a status and the settings land in their tables", async () => {
    const settings: Change = {
      seq: 2,
      entity: "staff_attendance_settings",
      entity_id: BIZ,
      op: "upsert",
      data: { id: BIZ, late_tolerance_min: 15, early_tolerance_min: 5, breaks_enabled: true },
    };
    expect(await applyChanges(store, [status(), settings], () => NOW)).toEqual({ written: 2, skipped: 0 });
    expect((await store.get<StatusRow>(STATUS_TABLE, M1))?.shift_end).toBe("16:00");
    expect((await store.get(SETTINGS_TABLE, BIZ))?.breaks_enabled).toBe(true);
  });

  test("an archived status keeps its row, marked", async () => {
    await applyChanges(store, [status()], () => NOW);
    await applyChanges(store, [{ ...status(), op: "archive", data: undefined }], () => NOW);
    const row = await store.get<StatusRow>(STATUS_TABLE, M1);
    expect(row?.archived_at).toBe(NOW.toISOString());
    expect(row?.name).toBe("Sari");
  });

  test("a malformed status is skipped and counted", async () => {
    expect(await applyChanges(store, [status({ status: "gone" })], () => NOW)).toEqual({
      written: 0,
      skipped: 1,
    });
  });

  test("the module's tables are part of the local database", () => {
    expect(MODULE_TABLES).toContain(STATUS_TABLE);
    expect(MODULE_TABLES).toContain(SETTINGS_TABLE);
  });
});

describe("attendance buttons", () => {
  test("out offers clock in only; in offers clock out (break only when on); a break ends first", () => {
    expect(actionsFor(undefined, true)).toEqual(["clock_in"]);
    expect(actionsFor("out", false)).toEqual(["clock_in"]);
    expect(actionsFor("in", false)).toEqual(["clock_out"]);
    expect(actionsFor("in", true)).toEqual(["clock_out", "break_start"]);
    expect(actionsFor("break", true)).toEqual(["break_end", "clock_out"]);
  });
  test("what each kind leads to", () => {
    expect(statusAfter("clock_in")).toBe("in");
    expect(statusAfter("break_start")).toBe("break");
    expect(statusAfter("break_end")).toBe("in");
    expect(statusAfter("clock_out")).toBe("out");
  });
  test("breaks follow the synced setting", () => {
    expect(breaksEnabled([])).toBe(false);
    expect(
      breaksEnabled([
        {
          id: BIZ,
          late_tolerance_min: 10,
          early_tolerance_min: 10,
          breaks_enabled: true,
          radius_m: 100,
          outlet_latitude: null,
          outlet_longitude: null,
          archived_at: null,
        },
      ]),
    ).toBe(true);
  });
  test("clock text is in the business zone", () => {
    expect(clockText("2026-12-09T01:03:00Z", "Asia/Jakarta")).toBe("08.03");
    expect(clockText(null, "Asia/Jakarta")).toBe("");
  });
  test("who is in: not out, not archived, not stale", () => {
    const row = (
      id: string,
      name: string,
      s: StatusRow["status"],
      since: string,
      archived: string | null = null,
    ): StatusRow => ({
      id,
      name,
      status: s,
      since,
      shift_start: null,
      shift_end: null,
      archived_at: archived,
    });
    const rows = [
      row(M2, "Budi", "in", "2026-12-09T01:00:00Z"),
      row(M1, "Ani", "break", "2026-12-09T03:00:00Z"),
      row("x1", "Out", "out", "2026-12-09T01:00:00Z"),
      row("x2", "Gone", "in", "2026-12-09T01:00:00Z", "2026-12-09T02:00:00Z"),
      row("x3", "Forgot", "in", "2026-12-07T01:00:00Z"),
    ];
    expect(presentNow(rows, NOW).map((r) => r.name)).toEqual(["Ani", "Budi"]);
  });
});

describe("attendance writes", () => {
  test("clock in changes the status here and queues one mutation in the same write", async () => {
    const next = await clock(host, undefined, "clock_in", NOW);
    expect(next.status).toBe("in");
    expect(next.id).toBe(M1);
    expect((await store.get<StatusRow>(STATUS_TABLE, M1))?.since).toBe(NOW.toISOString());
    const out = await store.pendingMutations();
    expect(out).toHaveLength(1);
    expect(out[0]?.type).toBe(CLOCK);
    expect(out[0]?.actor_id).toBe(M1);
    expect(out[0]?.payload).toMatchObject({ kind: "clock_in" });
    expect(typeof (out[0]?.payload as { event_id: string } | undefined)?.event_id).toBe("string");
    expect(kicks).toBe(1);
  });

  test("every tap is its own event, so a second tap is a second row and never a duplicate id", async () => {
    const a = await clock(host, undefined, "clock_in", NOW);
    await clock(host, a, "clock_out", NOW);
    const out = await store.pendingMutations();
    expect(out.map((m) => (m.payload as { kind: string }).kind)).toEqual(["clock_in", "clock_out"]);
    const ids = out.map((m) => (m.payload as { event_id: string }).event_id);
    expect(new Set(ids).size).toBe(2);
    expect((await store.get<StatusRow>(STATUS_TABLE, M1))?.status).toBe("out");
  });

  test("nobody signed in: nothing is written", async () => {
    await store.setMeta(META.session, undefined);
    await expect(clock(host, undefined, "clock_in", NOW)).rejects.toThrow();
    expect(await store.pendingMutations()).toHaveLength(0);
  });
});

describe("attendance location", () => {
  const outlet = { lat: -6.2, lng: 106.8 };
  const settings = (over: object = {}) =>
    [
      {
        id: BIZ,
        late_tolerance_min: 10,
        early_tolerance_min: 10,
        breaks_enabled: false,
        radius_m: 100,
        outlet_latitude: outlet.lat,
        outlet_longitude: outlet.lng,
        archived_at: null,
        ...over,
      },
    ] as never;

  test("distance is the great circle in whole metres", () => {
    expect(distanceM(outlet, outlet)).toBe(0);
    // 0.001 degree of latitude is about 111 m
    expect(distanceM(outlet, { lat: -6.201, lng: 106.8 })).toBe(111);
    expect(distanceM({ lat: 0, lng: 0 }, { lat: 0, lng: 1 })).toBe(111195);
  });

  test("not checked without outlet coordinates, without a fix, and the locator is not even asked", async () => {
    let asked = 0;
    const locate = async () => {
      asked++;
      return { lat: -6.2005, lng: 106.8 };
    };
    expect(await measure(settings({ outlet_latitude: null }), locate)).toBeNull();
    expect(asked).toBe(0);
    expect(await measure(settings(), async () => null)).toBeNull();
    expect(await measure(settings(), locate)).toBe(56);
    expect(outletPoint(settings({ archived_at: "x" }))).toBeNull();
  });

  test("the settings row keeps the radius and the outlet coordinates", async () => {
    await applyChanges(store, [
      {
        seq: 3,
        entity: "staff_attendance_settings",
        entity_id: BIZ,
        op: "upsert",
        data: {
          id: BIZ,
          radius_m: 250,
          outlet_latitude: -6.2,
          outlet_longitude: 106.8,
          breaks_enabled: true,
        },
      },
    ]);
    const row = await store.get<SettingsRow>(SETTINGS_TABLE, BIZ);
    expect(row?.radius_m).toBe(250);
    expect(row?.outlet_latitude).toBe(-6.2);
  });

  test("a clock carries only the measured distance, never coordinates", async () => {
    await clock(host, undefined, "clock_in", NOW, 56);
    await clock(host, undefined, "clock_out", NOW, null);
    const [a, b] = await store.pendingMutations();
    expect(a?.payload).toMatchObject({ kind: "clock_in", distance_m: 56 });
    expect(Object.keys(a?.payload as object).sort()).toEqual(["distance_m", "event_id", "kind"]);
    expect(Object.keys(b?.payload as object).sort()).toEqual(["event_id", "kind"]);
  });
});

describe("attendance in the registry", () => {
  test("nothing shows while the module is off; the nav slot appears when it is on", async () => {
    const registry = new ModuleRegistry([attendanceModule]);
    await syncRegistry(store, registry, () => NOW);
    expect(registry.isActive(ATTENDANCE_KEY)).toBe(false);
    expect(registry.entries("cashier.nav")).toHaveLength(0);
    await store.write({
      puts: [
        {
          table: MODULES_TABLE,
          row: { id: "mod1", key: ATTENDANCE_KEY, trial_ends_at: null, archived_at: null },
        },
      ],
    });
    await syncRegistry(store, registry, () => NOW);
    expect(registry.isActive(ATTENDANCE_KEY)).toBe(true);
    expect(registry.entries("cashier.nav")).toHaveLength(1);
  });
});

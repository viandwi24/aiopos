import { describe, expect, test } from "bun:test";
import { type BusinessModule, type DailyTally, toModule, toTally } from "./api.js";
import {
  activeKeys,
  dateText,
  groupModules,
  hourBars,
  hourLabel,
  isExample,
  moduleInfo,
  sinceText,
  trialText,
} from "./summary.js";

const mod = (
  key: string,
  status: BusinessModule["status"],
  extra: Partial<BusinessModule> = {},
): BusinessModule => ({
  key,
  name: key,
  status,
  trial_ends_at: null,
  enabled_at: null,
  disabled_at: null,
  ...extra,
});

describe("which modules run", () => {
  test("active and trial run, disabled does not", () => {
    expect(activeKeys([mod("a", "active"), mod("b", "trial"), mod("c", "disabled")])).toEqual(["a", "b"]);
  });
  test("a known module has a name, an unknown one shows its key", () => {
    expect(moduleInfo("insights.daily_tally").name).toBe("Penjualan harian per jam");
    expect(moduleInfo("x.unknown")).toEqual({ name: "x.unknown", about: "" });
    expect(moduleInfo("x.unknown", "Meja")).toEqual({ name: "Meja", about: "" });
  });
  test("a trial says when it ends, in Jakarta time", () => {
    const trial = mod("a", "trial", { trial_ends_at: "2026-12-20T20:00:00Z" });
    expect(trialText(trial)).toBe("Uji coba sampai 21 Desember 2026");
    expect(trialText(mod("a", "active"))).toBeNull();
  });
});

describe("the Modul page groups", () => {
  const all = [
    "insights.daily_tally",
    "fnb.tables",
    "fnb.kitchen",
    "sales.online_orders",
    "finance.accounting",
    "x.unknown",
  ].map((key) => ({ key }));

  test("every module the app knows has a name and one line about it", () => {
    for (const key of [
      "fnb.tables",
      "fnb.qr_order",
      "fnb.kitchen",
      "fnb.recipes",
      "inventory.purchasing",
      "finance.accounting",
      "loyalty.promo",
      "staff.attendance",
      "crm.broadcast",
      "sales.marketplace",
      "sales.online_orders",
      "insights.daily_tally",
    ])
      expect(moduleInfo(key).about).not.toBe("");
  });

  test("a food business sees Restoran dan kafe first, others after the general groups; the demo is last and marked", () => {
    expect(groupModules(all, "fnb").map((g) => g.id)).toEqual(["fnb", "stock", "online", "other", "example"]);
    expect(groupModules(all, "retail").map((g) => g.id)).toEqual([
      "stock",
      "online",
      "fnb",
      "other",
      "example",
    ]);
    expect(isExample("insights.daily_tally")).toBe(true);
    expect(isExample("fnb.tables")).toBe(false);
    expect(
      groupModules(all, "fnb")
        .find((g) => g.id === "example")
        ?.items.map((i) => i.key),
    ).toEqual(["insights.daily_tally"]);
  });
});

describe("reading the server's answers", () => {
  test("a module needs a key and a known status", () => {
    expect(toModule({ key: "a", status: "active", enabled_at: "2026-12-08T01:00:00Z" })?.enabled_at).toBe(
      "2026-12-08T01:00:00Z",
    );
    expect(toModule({ key: "", status: "active" })).toBeNull();
    expect(toModule({ key: "a", status: "paused" })).toBeNull();
    expect(toModule(null)).toBeNull();
  });

  const good = {
    date: "2026-12-09",
    timezone: "Asia/Jakarta",
    gross_only: true,
    counting_since: "2026-12-08T03:00:00Z",
    order_count: 3,
    revenue: 90000,
    hours: [
      { hour: 14, order_count: 1, revenue: 20000 },
      { hour: 9, order_count: 2, revenue: 70000 },
    ],
  };

  test("hours come back sorted", () => {
    expect(toTally(good)?.hours.map((h) => h.hour)).toEqual([9, 14]);
  });
  test("an answer with a wrong number is refused as a whole", () => {
    expect(toTally({ ...good, revenue: -1 })).toBeNull();
    expect(toTally({ ...good, revenue: 1.5 })).toBeNull();
    expect(toTally({ ...good, hours: [{ hour: 24, order_count: 1, revenue: 1 }] })).toBeNull();
    expect(toTally({ ...good, date: undefined })).toBeNull();
  });
  test("gross_only is true unless the server says false, and a module takes its name from the server", () => {
    expect(toTally(good)?.gross_only).toBe(true);
    expect(toTally({ ...good, gross_only: false })?.gross_only).toBe(false);
    expect(toTally(good)?.counting_since).toBe("2026-12-08T03:00:00Z");
    expect(toModule({ key: "a", name: "Ringkasan harian", status: "active" })?.name).toBe("Ringkasan harian");
    expect(toModule({ key: "a", status: "active" })?.name).toBe("a");
  });
  test("no hours is a day without sales", () => {
    expect(toTally({ ...good, order_count: 0, revenue: 0, hours: undefined })?.hours).toEqual([]);
  });
});

describe("the daily-sales card text", () => {
  test("the day is written out", () => {
    expect(dateText("2026-12-09")).toBe("Rabu, 9 Desember 2026");
    expect(dateText("nonsense")).toBe("nonsense");
  });
  test("since is the day in the business zone", () => {
    const tally = (since: string | null): DailyTally => ({
      date: "2026-12-09",
      timezone: "Asia/Jakarta",
      gross_only: true,
      counting_since: since,
      order_count: 0,
      revenue: 0,
      hours: [],
    });
    // 20:00 UTC is already the next day in Jakarta.
    expect(sinceText(tally("2026-12-08T20:00:00Z"))).toBe("Dihitung sejak modul aktif 9 Desember 2026.");
    expect(sinceText(tally(null))).toBeNull();
  });
  test("hour labels wrap at midnight", () => {
    expect(hourLabel(9)).toBe("09.00–10.00");
    expect(hourLabel(23)).toBe("23.00–00.00");
  });
  test("bars run from the first to the last hour with sales, an empty hour in between is an empty bar", () => {
    const bars = hourBars([
      { hour: 9, order_count: 2, revenue: 70000 },
      { hour: 11, order_count: 1, revenue: 35000 },
    ]);
    expect(bars.map((b) => [b.hour, b.percent])).toEqual([
      [9, 100],
      [10, 0],
      [11, 50],
    ]);
    expect(bars[0]?.text).toBe("09.00–10.00: 2 transaksi, Rp70.000");
    expect(hourBars([])).toEqual([]);
  });
  test("the server's 24 rows, quiet hours as zero, give the same bars", () => {
    const all = Array.from({ length: 24 }, (_, hour) => ({
      hour,
      order_count: hour === 9 ? 2 : hour === 11 ? 1 : 0,
      revenue: hour === 9 ? 70000 : hour === 11 ? 35000 : 0,
    }));
    expect(hourBars(all).map((b) => [b.hour, b.percent])).toEqual([
      [9, 100],
      [10, 0],
      [11, 50],
    ]);
    expect(hourBars(all.map((h) => ({ ...h, order_count: 0, revenue: 0 })))).toEqual([]);
  });
});

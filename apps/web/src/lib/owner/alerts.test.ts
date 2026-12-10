import { describe, expect, test } from "bun:test";
import type { Schemas } from "@pos/contracts";
import { ownerAlerts, phoneAmount } from "./alerts.js";

type Device = Schemas["Device"];
type ShiftSummary = Schemas["ShiftSummary"];

function device(over: Partial<Device>): Device {
  return {
    id: "d",
    code: "K1",
    name: "Kasir",
    role: "cashier",
    platform: "android",
    outlet_id: "o",
    paired_at: "2026-12-01T00:00:00Z",
    status: "active",
    pending_mutations: 0,
    held_mutations: 0,
    idle: false,
    ...over,
  };
}

function shift(over: Partial<ShiftSummary>): ShiftSummary {
  return {
    id: "s",
    outlet_id: "o",
    outlet_name: "Pusat",
    device_id: "d",
    device_code: "K1",
    device_name: "Kasir",
    status: "closed",
    opened_by: { id: "p", name: "Sari" },
    opened_at: "2026-12-09T01:00:00Z",
    opening_cash: 200000,
    ...over,
  };
}

describe("owner alerts", () => {
  test("nothing to look at gives an empty list", () => {
    expect(ownerAlerts({ devices: [device({})], shifts: [shift({ variance: 0 })], notSynced: [] })).toEqual(
      [],
    );
  });

  test("a short drawer comes first and links to its shift; hidden variances never alert", () => {
    const alerts = ownerAlerts({
      shifts: [
        shift({ id: "a", variance: 5000 }),
        shift({ id: "b", variance: -12000, device_code: "K2" }),
        shift({ id: "c", variance: null }),
      ],
    });
    expect(alerts.map((x) => x.id)).toEqual(["variance-b", "variance-a"]);
    expect(alerts[0]).toMatchObject({ tone: "destructive", href: "/admin/shift/b" });
    expect(alerts[0]?.text).toContain("−Rp12.000");
    expect(alerts[0]?.text).toContain("K2");
  });

  test("tablets: pending sync counted once per tablet from both sources, idle separately, revoked ignored", () => {
    const alerts = ownerAlerts({
      notSynced: ["K1", "K3"],
      devices: [
        device({ code: "K1", pending_mutations: 4 }),
        device({ id: "d2", code: "K2", idle: true }),
        device({ id: "d4", code: "K4", status: "revoked", pending_mutations: 9 }),
      ],
    });
    expect(alerts.find((x) => x.id === "not-synced")?.text).toContain("2 tablet");
    expect(alerts.find((x) => x.id === "idle")?.text).toContain("1 tablet");
  });

  test("shifts flagged for review", () => {
    expect(ownerAlerts({ shifts: [shift({ status: "conflict" })] }).map((x) => x.id)).toEqual(["conflict-s"]);
  });

  test("kasbon due today or earlier links to the kasbon list; none due gives no alert", () => {
    const alerts = ownerAlerts({ receivablesDue: { count: 2, amount: 150000 } });
    expect(alerts.map((x) => [x.id, x.href])).toEqual([["receivables-due", "/admin/pelanggan/kasbon"]]);
    expect(alerts[0]?.text).toContain("2 kasbon jatuh tempo");
    expect(ownerAlerts({ receivablesDue: { count: 0, amount: 0 } })).toEqual([]);
  });

  test("sync reviews and orphan payments become alerts that link to their screens", () => {
    const alerts = ownerAlerts({ syncReviews: 2, orphanPayments: 1 });
    expect(alerts.map((a) => a.href)).toEqual(["/admin/pembayaran", "/admin/sinkron"]);
    expect(ownerAlerts({ syncReviews: 0, orphanPayments: null })).toEqual([]);
  });

  test("big figures shrink on the phone", () => {
    expect(phoneAmount(158400)).toBe("Rp158.400");
    expect(phoneAmount(12_500_000)).toBe("Rp12,5 jt");
  });
});

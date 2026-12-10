import { describe, expect, test } from "bun:test";
import type { AuditEntry, DataExport, SupportGrant } from "./api.js";
import {
  actionLabel,
  actorLabel,
  auditQuery,
  defaultAuditFilter,
  detailLines,
  isAuditFiltered,
  whereLabel,
} from "./audit.js";
import { activeGrant, exportState, totalRows } from "./export.js";

function entry(over: Partial<AuditEntry> = {}): AuditEntry {
  return {
    id: "1",
    action: "settings.updated",
    target_type: "settings",
    target_id: null,
    actor_id: null,
    actor_name: null,
    approver_id: null,
    approver_name: null,
    device_id: null,
    device_name: null,
    outlet_id: null,
    outlet_name: null,
    data: {},
    created_at: "2026-12-09T03:00:00Z",
    ...over,
  };
}

describe("audit log", () => {
  test("known actions read as Indonesian, unknown ones keep their code", () => {
    expect(actionLabel("settings.updated")).toBe("Pengaturan usaha diubah");
    expect(actionLabel("something.new")).toBe("something.new");
  });

  test("who did it", () => {
    expect(actorLabel(entry({ actor_name: "Budi" }))).toBe("Budi");
    expect(actorLabel(entry({ action: "support_access.used" }))).toBe("Tim dukungan");
    expect(actorLabel(entry({ device_name: "K1 · Depan" }))).toBe("K1 · Depan");
    expect(actorLabel(entry())).toBe("Sistem");
  });

  test("where it happened", () => {
    expect(whereLabel(entry(), true)).toBe("Seluruh usaha");
    expect(whereLabel(entry({ outlet_name: "Pusat" }), false)).toBe("Pusat");
    expect(whereLabel(entry({ outlet_name: "Pusat", device_name: "K1", actor_name: "Ani" }), true)).toBe(
      "Pusat · K1",
    );
  });

  test("details", () => {
    expect(detailLines({ a: "x", b: { old: 1, new: 2 } })).toEqual(["a: x", 'b: {"old":1,"new":2}']);
  });

  test("filter and query", () => {
    const f = defaultAuditFilter("2026-12-09");
    expect(f.from).toBe("2026-11-10");
    expect(isAuditFiltered(f, "2026-12-09")).toBe(false);
    expect(auditQuery({ ...f, action: "cash.pay_out", outlet: "o1" })).toEqual({
      ok: true,
      query: { from: "2026-11-10", to: "2026-12-09", action: "cash.pay_out", outlet_id: "o1" },
    });
    const bad = auditQuery({ ...f, from: "2026-12-10" });
    expect(bad.ok).toBe(false);
  });
});

describe("export and support access", () => {
  const ready: DataExport = {
    id: "e1",
    status: "ready",
    file_name: "x.zip",
    file_size: 10,
    row_counts: { "produk.csv": 3, "pelanggan.csv": 2 },
    error: null,
    created_at: "2026-12-09T03:00:00Z",
    finished_at: "2026-12-09T03:00:01Z",
    expires_at: "2026-12-16T03:00:00Z",
  };

  test("a ready export past its expiry is expired", () => {
    expect(exportState(ready, new Date("2026-12-10T00:00:00Z"))).toBe("ready");
    expect(exportState(ready, new Date("2026-12-17T00:00:00Z"))).toBe("expired");
    expect(totalRows(ready)).toBe(5);
  });

  test("the active grant", () => {
    const g = (status: SupportGrant["status"]): SupportGrant => ({
      id: status,
      status,
      access: "read",
      note: null,
      starts_at: "",
      expires_at: "",
      revoked_at: null,
      granted_by_name: null,
      revoked_by_name: null,
      created_at: "",
    });
    expect(activeGrant([g("revoked"), g("expired")])).toBeNull();
    expect(activeGrant([g("expired"), g("active")])?.id).toBe("active");
  });
});

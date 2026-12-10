import { describe, expect, test } from "bun:test";
import type { SyncStatus } from "@pos/sync";
import { syncView } from "./view";

const base: SyncStatus = {
  kind: "synced",
  pending: 0,
  online: true,
  syncing: false,
  stalled: false,
  oldestPendingMs: null,
  staleQueue: false,
  needsReview: 0,
  lastSyncAt: null,
  lastError: null,
  deviceRejected: false,
  dataLost: false,
  clockSkewMs: 0,
  clockWarning: false,
};

describe("syncView", () => {
  test("nothing to show without sync", () => {
    expect(syncView(null)).toBeNull();
  });
  test("synced, pending, stalled, offline, review", () => {
    expect(syncView(base)).toMatchObject({ tone: "success", label: "Tersinkron" });
    expect(syncView({ ...base, pending: 3 })).toMatchObject({
      tone: "accent",
      label: "Menunggu sinkron (3)",
    });
    expect(syncView({ ...base, pending: 3, stalled: true })?.tone).toBe("warning");
    expect(syncView({ ...base, online: false })).toMatchObject({ tone: "neutral", label: "Offline" });
    expect(syncView({ ...base, online: false, pending: 2 })).toMatchObject({
      tone: "warning",
      label: "Offline, 2 belum terkirim",
    });
    expect(syncView({ ...base, online: false, pending: 2, needsReview: 1 })).toMatchObject({
      tone: "danger",
      label: "1 perlu ditinjau",
    });
  });
  test("every state has a sentence that says what it means", () => {
    for (const s of [base, { ...base, pending: 1 }, { ...base, online: false }, { ...base, needsReview: 1 }])
      expect(syncView(s)?.sentence.length).toBeGreaterThan(10);
  });
});

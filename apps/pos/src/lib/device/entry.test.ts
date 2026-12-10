import { expect, test } from "bun:test";
import { IDBFactory } from "fake-indexeddb";
import { IDENTITY } from "../cashier/fixtures";
import { openCashierStore } from "../cashier/store";
import { entryPath } from "./entry";
import { deviceState, markRevoked, savePairing } from "./storage";

test("a new tablet goes to pairing, a paired or revoked one to the cashier", async () => {
  const store = await openCashierStore(new IDBFactory());
  expect(entryPath(await deviceState(store))).toBe("/pasang");
  await savePairing(store, { identity: IDENTITY, token: "test-token" });
  expect(entryPath(await deviceState(store))).toBe("/kasir");
  await markRevoked(store, new Date("2026-12-09T00:00:00Z"));
  expect(entryPath(await deviceState(store))).toBe("/kasir");
});

test("a store that cannot be read sends to the cashier, which explains the problem", () => {
  expect(entryPath(null)).toBe("/kasir");
});

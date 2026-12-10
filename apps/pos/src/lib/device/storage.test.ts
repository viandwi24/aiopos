import { describe, expect, test } from "bun:test";
import { IDBFactory } from "fake-indexeddb";
import { IDENTITY } from "../cashier/fixtures";
import { openCashierStore } from "../cashier/store";
import { deviceState, META_TOKEN, markRevoked, readIdentity, readToken, savePairing } from "./storage";

describe("what pairing keeps on the device", () => {
  test("a new store is unpaired", async () => {
    const store = await openCashierStore(new IDBFactory());
    expect(await deviceState(store)).toBe("unpaired");
    expect(await readIdentity(store)).toBeUndefined();
  });

  test("identity and token come back after the app is closed and opened again", async () => {
    const factory = new IDBFactory();
    let store = await openCashierStore(factory);
    await savePairing(store, { identity: IDENTITY, token: "pdv_x" });
    store.close();
    store = await openCashierStore(factory);
    expect(await deviceState(store)).toBe("paired");
    expect(await readIdentity(store)).toEqual(IDENTITY);
    expect(await readToken(store)).toBe("pdv_x");
  });

  test("a revoked device is told apart, and a new pairing clears it", async () => {
    const store = await openCashierStore(new IDBFactory());
    await savePairing(store, { identity: IDENTITY, token: "pdv_old" });
    await markRevoked(store, new Date("2026-12-09T03:00:00Z"));
    expect(await deviceState(store)).toBe("revoked");
    await savePairing(store, { identity: IDENTITY, token: "pdv_new" });
    expect(await deviceState(store)).toBe("paired");
    expect(await readToken(store)).toBe("pdv_new");
  });

  test("the token is never inside the identity the cashier screen reads", async () => {
    const store = await openCashierStore(new IDBFactory());
    await savePairing(store, { identity: IDENTITY, token: "pdv_secret" });
    expect(JSON.stringify(await readIdentity(store))).not.toContain("pdv_secret");
  });

  test("a tab closed halfway through pairing again after a revoke still says revoked", async () => {
    const store = await openCashierStore(new IDBFactory());
    await savePairing(store, { identity: IDENTITY, token: "pdv_old" });
    await markRevoked(store, new Date("2026-12-09T03:00:00Z"));

    // The writes stop after `allowed` of them, as if the tab was closed there.
    for (const allowed of [0, 1, 2]) {
      let writes = 0;
      const dying = Object.create(store, {
        setMeta: {
          value: async (key: string, value: unknown) => {
            if (writes++ >= allowed) throw new Error("tab closed");
            return store.setMeta(key, value);
          },
        },
      }) as typeof store;
      await expect(
        savePairing(dying, { identity: { ...IDENTITY, device_code: "K9" }, token: `pdv_new_${allowed}` }),
      ).rejects.toThrow("tab closed");
      expect(await deviceState(store)).toBe("revoked");
    }
  });

  test("a first pairing closed after the token alone is still unpaired", async () => {
    const store = await openCashierStore(new IDBFactory());
    await store.setMeta(META_TOKEN, "pdv_half");
    expect(await deviceState(store)).toBe("unpaired");
  });
});

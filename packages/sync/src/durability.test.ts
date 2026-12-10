import { describe, expect, test } from "bun:test";
import { IDBFactory } from "fake-indexeddb";
import {
  checkLocalData,
  type MarkerStorage,
  markInstalled,
  persistentStorageState,
  requestPersistentStorage,
} from "./durability";
import { openIndexedDbStore } from "./indexeddb";

function memoryMarkers(): MarkerStorage & { data: Map<string, string> } {
  const data = new Map<string, string>();
  return { data, getItem: (k) => data.get(k) ?? null, setItem: (k, v) => void data.set(k, v) };
}

describe("persistent storage", () => {
  test("persist() granted", async () => {
    expect(await requestPersistentStorage({ persist: async () => true })).toBe("persistent");
  });

  test("persist() refused is best effort, not an error", async () => {
    expect(await requestPersistentStorage({ persist: async () => false, persisted: async () => false })).toBe(
      "best_effort",
    );
  });

  test("already persistent counts even if persist() says no again", async () => {
    expect(await requestPersistentStorage({ persist: async () => false, persisted: async () => true })).toBe(
      "persistent",
    );
  });

  test("no API, or an API that throws, is unsupported", async () => {
    expect(await requestPersistentStorage({})).toBe("unsupported");
    expect(await requestPersistentStorage(undefined)).toBe("unsupported");
    expect(
      await requestPersistentStorage({
        persist: async () => {
          throw new Error("blocked");
        },
      }),
    ).toBe("unsupported");
  });

  test("state can be read without asking", async () => {
    expect(await persistentStorageState({ persisted: async () => true })).toBe("persistent");
    expect(await persistentStorageState({ persisted: async () => false })).toBe("best_effort");
    expect(await persistentStorageState({})).toBe("unsupported");
  });
});

describe("lost database detection", () => {
  const device = "0193a6f2-0000-7000-8000-00000000d001";

  test("a device that was never installed is new", async () => {
    const store = await openIndexedDbStore({ name: "d-new", factory: new IDBFactory() });
    expect((await checkLocalData(store, memoryMarkers())).state).toBe("new");
  });

  test("after install the database and the marker agree", async () => {
    const store = await openIndexedDbStore({ name: "d-ok", factory: new IDBFactory() });
    const markers = memoryMarkers();
    const marker = await markInstalled(store, { device_id: device }, markers);
    expect(marker.lost_count).toBe(0);
    expect(await checkLocalData(store, markers)).toEqual({ state: "ok", marker });
  });

  test("an empty database with a marker is a LOSS, not a new device", async () => {
    const markers = memoryMarkers();
    const first = await openIndexedDbStore({ name: "d-lost", factory: new IDBFactory() });
    await markInstalled(first, { device_id: device }, markers);
    first.close();
    // the browser threw the database away: same marker, brand new empty database
    const wiped = await openIndexedDbStore({ name: "d-lost", factory: new IDBFactory() });
    const state = await checkLocalData(wiped, markers);
    expect(state.state).toBe("lost");
    if (state.state !== "lost") return;
    expect(state.marker.device_id).toBe(device);

    // setting up again clears the loss and counts it
    const again = await markInstalled(wiped, { device_id: device, previous: state.marker }, markers);
    expect(again.lost_count).toBe(1);
    expect((await checkLocalData(wiped, markers)).state).toBe("ok");
  });

  test("a cleared marker with an intact database is put back", async () => {
    const store = await openIndexedDbStore({ name: "d-marker", factory: new IDBFactory() });
    await markInstalled(store, { device_id: device }, memoryMarkers());
    const emptyMarkers = memoryMarkers();
    expect((await checkLocalData(store, emptyMarkers)).state).toBe("ok");
    expect(emptyMarkers.data.size).toBe(1);
  });

  test("no marker storage at all never breaks a sale; it only weakens detection", async () => {
    const store = await openIndexedDbStore({ name: "d-none", factory: new IDBFactory() });
    await markInstalled(store, { device_id: device }, undefined);
    expect((await checkLocalData(store, undefined)).state).toBe("ok");
    const blocked: MarkerStorage = {
      getItem: () => null,
      setItem: () => {
        throw new Error("quota");
      },
    };
    expect((await markInstalled(store, { device_id: device }, blocked)).device_id).toBe(device);
  });
});

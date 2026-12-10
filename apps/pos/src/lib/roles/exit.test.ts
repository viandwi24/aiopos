import { beforeEach, describe, expect, test } from "bun:test";
import type { LocalStore } from "@pos/sync";
import { IDBFactory } from "fake-indexeddb";
import { inlineVerifier } from "../cashier/pin/inline";
import { makePhc } from "../cashier/pin/make";
import { inPageLocks } from "../cashier/repository";
import { openCashierStore } from "../cashier/store";
import { KioskExit } from "./exit";
import { META_EXIT_PIN } from "./role";

const LIGHT = { m: 64, t: 1, p: 1 };
let store: LocalStore;
let clock: number;
let exit: KioskExit;

beforeEach(async () => {
  store = await openCashierStore(new IDBFactory());
  clock = Date.parse("2026-12-09T08:00:00Z");
  await store.setMeta(META_EXIT_PIN, makePhc("246810", LIGHT));
  exit = new KioskExit(store, inlineVerifier, { locks: inPageLocks(), now: () => clock });
});

describe("kiosk exit PIN", () => {
  test("no hash, no way out: a kiosk without an exit PIN offers nothing", async () => {
    await store.setMeta(META_EXIT_PIN, null);
    expect(await exit.choices()).toEqual([]);
    expect(await exit.attempt("246810")).toEqual({ ok: false, reason: "unknown" });
  });

  test("the right PIN leaves", async () => {
    const [c] = await exit.choices();
    expect(c?.pin_length).toBe(6);
    expect((await exit.attempt("246810")).ok).toBe(true);
  });

  test("wrong PINs count down, five lock it for five minutes, and a right PIN does not pass while locked", async () => {
    expect(await exit.attempt("000000")).toEqual({ ok: false, reason: "wrong", remaining: 4 });
    for (let i = 0; i < 3; i++) await exit.attempt("000000");
    const fifth = await exit.attempt("000000");
    expect(fifth).toMatchObject({ ok: false, reason: "locked", fresh: true });
    expect(await exit.attempt("246810")).toMatchObject({ ok: false, reason: "locked", fresh: false });
    expect((await exit.choices())[0]?.locked_until).not.toBeNull();
    clock += 5 * 60_000 + 1;
    expect((await exit.attempt("246810")).ok).toBe(true);
  });

  test("a PIN of the wrong shape costs no hash and says wrong", async () => {
    expect(await exit.attempt("12")).toMatchObject({ ok: false, reason: "wrong" });
  });
});

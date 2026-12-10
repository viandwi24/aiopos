import { beforeEach, describe, expect, test } from "bun:test";
import type { LocalStore } from "@pos/sync";
import { IDBFactory } from "fake-indexeddb";
import { inPageLocks, META } from "../repository";
import { STAFF_TABLE, type StaffRow } from "../staff";
import { openCashierStore } from "../store";
import { inlineVerifier } from "./inline";
import { DEFAULT_POLICY } from "./lockout";
import { PinLogin } from "./login";
import { makePhc } from "./make";
import type { PinVerifier } from "./verifier";

const LIGHT = { m: 64, t: 1, p: 1 };
const SARI = "0193a6f2-9000-7000-8000-000000000301";
const BUDI = "0193a6f2-9000-7000-8000-000000000302";

function staff(id: string, name: string, pin: string, over: Partial<StaffRow> = {}): StaffRow {
  return {
    id,
    display_name: name,
    role: pin.length === 6 ? "manager" : "cashier",
    pin_hash: makePhc(pin, LIGHT),
    pin_length: pin.length,
    permissions: [],
    discount_limit_bp: 0,
    archived_at: null,
    ...over,
  };
}

let store: LocalStore;
let clock: number;
let checks: number;
let login: PinLogin;

const counting: PinVerifier = {
  check(pin, phc) {
    checks++;
    return inlineVerifier.check(pin, phc);
  },
};

async function put(...rows: StaffRow[]) {
  await store.write({ puts: rows.map((row) => ({ table: STAFF_TABLE, row })) });
}

beforeEach(async () => {
  store = await openCashierStore(new IDBFactory());
  clock = Date.parse("2026-12-09T08:00:00Z");
  checks = 0;
  login = new PinLogin(store, counting, { locks: inPageLocks(), now: () => clock });
  await put(staff(SARI, "Sari", "4821"), staff(BUDI, "Budi", "123456", { role: "manager" }));
});

describe("choices", () => {
  test("lists active staff by name, without the hash", async () => {
    await put(staff("0193a6f2-9000-7000-8000-000000000303", "Andi", "1111"));
    const list = await login.choices();
    expect(list.map((c) => c.display_name)).toEqual(["Andi", "Budi", "Sari"]);
    expect(JSON.stringify(list)).not.toContain("argon2id");
    expect(list[2]).toMatchObject({ id: SARI, role: "cashier", pin_length: 4, locked_until: null });
  });

  test("archived people and people without a hash are not offered", async () => {
    await put(staff(SARI, "Sari", "4821", { archived_at: "2026-12-09T00:00:00Z", pin_hash: "" }));
    expect((await login.choices()).map((c) => c.display_name)).toEqual(["Budi"]);
  });
});

describe("attempt", () => {
  test("the right PIN signs in: session is saved, lock mark is cleared, one hash was checked", async () => {
    await store.setMeta(META.lock, "idle");
    const r = await login.attempt(SARI, "4821");
    expect(r).toEqual({ ok: true, session: { membership_id: SARI, display_name: "Sari" } });
    expect(await store.getMeta(META.session)).toEqual({ membership_id: SARI, display_name: "Sari" });
    expect(await store.getMeta(META.lock)).toBeNull();
    expect(checks).toBe(1);
  });

  test("a wrong PIN says how many tries are left and does not sign in", async () => {
    expect(await login.attempt(SARI, "0000")).toEqual({ ok: false, reason: "wrong", remaining: 4 });
    expect(await login.attempt(SARI, "0001")).toEqual({ ok: false, reason: "wrong", remaining: 3 });
    expect(await store.getMeta(META.session)).toBeUndefined();
  });

  test("another person's PIN does not sign in as this person", async () => {
    expect((await login.attempt(SARI, "123456")).ok).toBe(false);
    expect((await login.attempt(BUDI, "4821")).ok).toBe(false);
  });

  test("five wrong PINs in a row lock that person for five minutes, with the right PIN too", async () => {
    for (let i = 0; i < 4; i++) await login.attempt(SARI, "0000");
    const fifth = await login.attempt(SARI, "0000");
    expect(fifth).toEqual({ ok: false, reason: "locked", until: clock + 5 * 60_000, fresh: true });

    const during = await login.attempt(SARI, "4821");
    expect(during).toEqual({ ok: false, reason: "locked", until: clock + 5 * 60_000, fresh: false });
    expect(checks).toBe(5); // a locked person costs no hash

    clock += 4 * 60_000 + 59_000;
    expect((await login.attempt(SARI, "4821")).ok).toBe(false);
    clock += 1_000;
    expect((await login.attempt(SARI, "4821")).ok).toBe(true);
  });

  test("the lock is per person: another cashier can still sign in", async () => {
    for (let i = 0; i < 5; i++) await login.attempt(SARI, "0000");
    expect((await login.choices()).find((c) => c.id === SARI)?.locked_until).toBe(clock + 5 * 60_000);
    expect((await login.attempt(BUDI, "123456")).ok).toBe(true);
  });

  test("the count survives a reload (it lives in the store) and a right PIN starts it over", async () => {
    for (let i = 0; i < 3; i++) await login.attempt(SARI, "0000");
    const reloaded = new PinLogin(store, counting, { locks: inPageLocks(), now: () => clock });
    expect(await reloaded.attempt(SARI, "0000")).toEqual({ ok: false, reason: "wrong", remaining: 1 });
    expect((await reloaded.attempt(SARI, "4821")).ok).toBe(true);
    expect(await reloaded.attempt(SARI, "0000")).toEqual({ ok: false, reason: "wrong", remaining: 4 });
  });

  test("after a lock ends the person gets five new tries", async () => {
    for (let i = 0; i < 5; i++) await login.attempt(SARI, "0000");
    clock += 5 * 60_000;
    expect(await login.attempt(SARI, "0000")).toEqual({ ok: false, reason: "wrong", remaining: 4 });
  });

  test("a clock set back does not stretch the lock past five minutes", async () => {
    for (let i = 0; i < 5; i++) await login.attempt(SARI, "0000");
    clock -= 24 * 3600_000;
    const r = await login.attempt(SARI, "4821");
    expect(r).toMatchObject({ ok: false, reason: "locked" });
    if (!r.ok && r.reason === "locked") expect(r.until - clock).toBeLessThanOrEqual(5 * 60_000);
  });

  test("a clock set back does not move the end of the lock: five minutes later the right PIN is accepted", async () => {
    for (let i = 0; i < 5; i++) await login.attempt(SARI, "0000");
    clock -= 24 * 3600_000;
    expect(await login.attempt(SARI, "4821")).toMatchObject({ ok: false, reason: "locked" });
    clock += 4 * 60_000 + 59_000;
    expect(await login.attempt(SARI, "4821")).toMatchObject({ ok: false, reason: "locked" });
    clock += 1_000;
    expect((await login.attempt(SARI, "4821")).ok).toBe(true);
  });

  test("the list also counts the lock down after a clock set back (it does not freeze at 5:00)", async () => {
    for (let i = 0; i < 5; i++) await login.attempt(SARI, "0000");
    clock -= 24 * 3600_000;
    const first = (await login.choices()).find((c) => c.id === SARI)?.locked_until;
    expect(first).toBe(clock + 5 * 60_000);
    clock += 2 * 60_000;
    expect((await login.choices()).find((c) => c.id === SARI)?.locked_until).toBe(first ?? 0);
    clock += 3 * 60_000;
    expect((await login.choices()).find((c) => c.id === SARI)?.locked_until).toBeNull();
  });

  test("tries made at the same time cannot beat the limit", async () => {
    const results = await Promise.all(Array.from({ length: 8 }, () => login.attempt(SARI, "0000")));
    expect(results.filter((r) => !r.ok && r.reason === "wrong").length).toBe(4);
    expect(results.filter((r) => !r.ok && r.reason === "locked").length).toBe(4);
    expect(checks).toBe(5);
  });

  test("a PIN of the wrong shape costs neither a try nor a hash", async () => {
    expect(await login.attempt(SARI, "12")).toEqual({ ok: false, reason: "wrong", remaining: 5 });
    expect(await login.attempt(SARI, "12a4")).toEqual({ ok: false, reason: "wrong", remaining: 5 });
    expect(checks).toBe(0);
  });

  test("a person who was removed is refused, even with the right PIN", async () => {
    await put(staff(SARI, "Sari", "4821", { archived_at: "2026-12-09T07:00:00Z", pin_hash: "" }));
    expect(await login.attempt(SARI, "4821")).toEqual({ ok: false, reason: "unknown" });
    expect(await login.attempt("0193a6f2-9000-7000-8000-00000000ffff", "4821")).toEqual({
      ok: false,
      reason: "unknown",
    });
  });

  test("a hash the device does not accept is reported as unusable and not counted", async () => {
    await put(
      staff(SARI, "Sari", "4821", {
        pin_hash: "$argon2id$v=19$m=99999999,t=1,p=1$AAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAA",
      }),
    );
    for (let i = 0; i < 7; i++)
      expect(await login.attempt(SARI, "4821")).toEqual({ ok: false, reason: "unusable" });
  });

  test("the default policy is the spec's: 5 tries, 5 minutes", () => {
    expect(DEFAULT_POLICY).toEqual({ maxAttempts: 5, lockMs: 300_000 });
  });

  test("a failing store is reported as unavailable, not as a wrong PIN", async () => {
    const broken = new PinLogin(
      { ...store, get: () => Promise.reject(new Error("disk")) } as unknown as LocalStore,
      counting,
      { locks: inPageLocks(), now: () => clock },
    );
    expect(await broken.attempt(SARI, "4821")).toEqual({ ok: false, reason: "unavailable" });
  });
});

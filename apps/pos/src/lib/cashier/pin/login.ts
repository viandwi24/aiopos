// Signing in with a PIN, on the device, offline (CORE-05, CORE-06). The person is chosen by name first, then the
// PIN is checked against that one person's hash: one hash per try, never one per staff member (decided on #21).
// Every try runs inside one lock, so a second tab or a quick double tap cannot get extra tries.

import type { LocalStore } from "@pos/sync";
import { type Locks, META } from "../repository";
import { activeStaff, STAFF_TABLE, type StaffChoice, type StaffRow } from "../staff";
import type { CashierSession } from "../types";
import { AttemptBook, type AttemptPolicy, DEFAULT_POLICY } from "./lockout";
import type { PinVerifier } from "./verifier";

export type LoginResult =
  | { ok: true; session: CashierSession }
  /** Wrong PIN; `remaining` tries are left before the lock. */
  | { ok: false; reason: "wrong"; remaining: number }
  /** Locked on this device until `until` (device ms). `fresh` is true on the try that caused it. */
  | { ok: false; reason: "locked"; until: number; fresh: boolean }
  /** That person is no longer on this device. */
  | { ok: false; reason: "unknown" }
  /** The stored hash is not one this device accepts. Not counted against the PIN. */
  | { ok: false; reason: "unusable" }
  /** The check itself failed (storage error); nothing was counted. */
  | { ok: false; reason: "unavailable" };

export interface PinLoginOptions {
  policy?: AttemptPolicy;
  now?: () => number;
  locks: Locks;
}

const LOCK_NAME = "pos-pin-attempts";

export class PinLogin {
  private readonly attempts: AttemptBook;
  private readonly now: () => number;
  private readonly locks: Locks;

  constructor(
    private readonly store: LocalStore,
    private readonly verifier: PinVerifier,
    options: PinLoginOptions,
  ) {
    this.now = options.now ?? Date.now;
    this.locks = options.locks;
    this.attempts = new AttemptBook(store, options.policy ?? DEFAULT_POLICY, this.now);
  }

  /** People the PIN screen offers, by name, with who is locked out now. */
  async choices(): Promise<StaffChoice[]> {
    // Reading the locks can save a cut one (a clock set back), so it takes the same lock as a try.
    const [rows, locks] = await Promise.all([
      this.store.list<StaffRow>(STAFF_TABLE),
      this.locks.request(LOCK_NAME, () => this.attempts.locks()),
    ]);
    return activeStaff(rows).map((r) => ({
      id: r.id,
      display_name: r.display_name,
      role: r.role,
      pin_length: r.pin_length,
      locked_until: locks[r.id] ?? null,
    }));
  }

  async remaining(staffId: string): Promise<number> {
    return this.locks.request(LOCK_NAME, () => this.attempts.remaining(staffId));
  }

  attempt(staffId: string, pin: string): Promise<LoginResult> {
    return this.locks
      .request(LOCK_NAME, async () => {
        const result = await this.run(staffId, pin);
        if (!result.ok) return result;
        await this.store.setMeta(META.session, result.session);
        await this.store.setMeta(META.lock, null);
        return result;
      })
      .catch(() => ({ ok: false, reason: "unavailable" }));
  }

  /**
   * A supervisor's PIN for one action (CORE-07): the same check and the same wrong-PIN lock as signing in, but
   * the signed-in person stays who they are. The caller decides whether this person may approve the action.
   */
  verify(staffId: string, pin: string): Promise<LoginResult> {
    return this.locks
      .request(LOCK_NAME, () => this.run(staffId, pin))
      .catch(() => ({ ok: false, reason: "unavailable" }));
  }

  private async run(staffId: string, pin: string): Promise<LoginResult> {
    const row = await this.store.get<StaffRow>(STAFF_TABLE, staffId);
    if (!row || row.archived_at || row.pin_hash === "") return { ok: false, reason: "unknown" };

    const lockedUntil = await this.attempts.lockedUntil(staffId);
    if (lockedUntil !== null) return { ok: false, reason: "locked", until: lockedUntil, fresh: false };

    // A PIN of the wrong shape can never be right; it neither costs a try nor a hash.
    if (!/^\d+$/.test(pin) || pin.length !== row.pin_length) {
      return { ok: false, reason: "wrong", remaining: await this.attempts.remaining(staffId) };
    }

    const check = await this.verifier.check(pin, row.pin_hash);
    if (check === "invalid") return { ok: false, reason: "unusable" };
    if (check === "mismatch") {
      const failed = await this.attempts.fail(staffId);
      return "locked_until" in failed
        ? { ok: false, reason: "locked", until: failed.locked_until, fresh: true }
        : { ok: false, reason: "wrong", remaining: failed.remaining };
    }

    await this.attempts.reset(staffId);
    const session: CashierSession = { membership_id: row.id, display_name: row.display_name };
    return { ok: true, session };
  }
}

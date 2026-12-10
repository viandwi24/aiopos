// The way out of kiosk mode (PKG-02, docs/specs/device-roles.md invariant 7). A kiosk stands in the customers' room
// and holds no staff rows: its exit is one PIN of its own, six digits chosen by the owner when the pairing code was
// made. The server hands this device one argon2id hash at pairing; the PIN is never here. Wrong tries are counted
// in the same attempt book as the till's PIN screen (five wrong in a row lock it for five minutes, CORE-05).

import type { LocalStore } from "@pos/sync";
import { AttemptBook, type AttemptPolicy, DEFAULT_POLICY } from "../cashier/pin/lockout";
import type { LoginResult } from "../cashier/pin/login";
import type { PinVerifier } from "../cashier/pin/verifier";
import type { Locks } from "../cashier/repository";
import type { StaffChoice } from "../cashier/staff";
import { META_EXIT_PIN } from "./role";

export const EXIT_PIN_LENGTH = 6;
const BOOK_KEY = "kiosk-exit";
const LOCK_NAME = "pos-pin-attempts";

export interface KioskExitOptions {
  locks: Locks;
  policy?: AttemptPolicy;
  now?: () => number;
}

export class KioskExit {
  private readonly attempts: AttemptBook;
  private readonly locks: Locks;

  constructor(
    private readonly store: LocalStore,
    private readonly verifier: PinVerifier,
    options: KioskExitOptions,
  ) {
    this.locks = options.locks;
    this.attempts = new AttemptBook(store, options.policy ?? DEFAULT_POLICY, options.now ?? Date.now);
  }

  /** The one "person" the PIN screen offers, or null when this kiosk has no exit PIN (paired before it existed). */
  async choices(): Promise<StaffChoice[]> {
    const hash = await this.store.getMeta<string>(META_EXIT_PIN);
    if (!hash) return [];
    const until = await this.locks.request(LOCK_NAME, () => this.attempts.lockedUntil(BOOK_KEY));
    return [
      { id: BOOK_KEY, display_name: "Petugas", role: "", pin_length: EXIT_PIN_LENGTH, locked_until: until },
    ];
  }

  /** Check a PIN. Same answers as the till's login, so the same PIN screen shows them. */
  attempt(pin: string): Promise<LoginResult> {
    return this.locks
      .request(LOCK_NAME, async (): Promise<LoginResult> => {
        const hash = await this.store.getMeta<string>(META_EXIT_PIN);
        if (!hash) return { ok: false, reason: "unknown" };
        const locked = await this.attempts.lockedUntil(BOOK_KEY);
        if (locked !== null) return { ok: false, reason: "locked", until: locked, fresh: false };
        if (!/^\d+$/.test(pin) || pin.length !== EXIT_PIN_LENGTH) {
          return { ok: false, reason: "wrong", remaining: await this.attempts.remaining(BOOK_KEY) };
        }
        const check = await this.verifier.check(pin, hash);
        if (check === "invalid") return { ok: false, reason: "unusable" };
        if (check === "mismatch") {
          const failed = await this.attempts.fail(BOOK_KEY);
          return "locked_until" in failed
            ? { ok: false, reason: "locked", until: failed.locked_until, fresh: true }
            : { ok: false, reason: "wrong", remaining: failed.remaining };
        }
        await this.attempts.reset(BOOK_KEY);
        return { ok: true, session: { membership_id: BOOK_KEY, display_name: "Petugas" } };
      })
      .catch(() => ({ ok: false, reason: "unavailable" }));
  }
}

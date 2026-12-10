// CORE-05 rule 5: five wrong PINs in a row lock that person on this device for five minutes. Counts live in the
// local store (meta), so a reload, a second tab or a restart does not give new tries. Policy numbers are
// arguments, not literals in the flow ("Nilai bisa diatur"); the defaults are the spec's.

import type { LocalStore } from "@pos/sync";
import { META } from "../repository";

export interface AttemptPolicy {
  maxAttempts: number;
  lockMs: number;
}

export const DEFAULT_POLICY: AttemptPolicy = { maxAttempts: 5, lockMs: 5 * 60_000 };

interface Entry {
  fails: number;
  /** Device time in ms; null while not locked. */
  locked_until: number | null;
}
type Book = Record<string, Entry>;

export type Failure = { locked_until: number } | { remaining: number };

/**
 * Every method that reads the book first "settles" it: a lock that ends further away than `lockMs` (the clock was set
 * back after the lock began) is cut to `now + lockMs` and the cut is saved, so the lock then runs down from there.
 * Settling can write, so call the methods inside the one lock that guards the book (`pos-pin-attempts`).
 */
export class AttemptBook {
  constructor(
    private readonly store: LocalStore,
    private readonly policy: AttemptPolicy = DEFAULT_POLICY,
    private readonly now: () => number = Date.now,
  ) {}

  private async read(): Promise<Book> {
    const stored = await this.store.getMeta<Book>(META.pinAttempts);
    const book: Book = stored && typeof stored === "object" ? stored : {};
    const cap = this.now() + this.policy.lockMs;
    let cut: Book | null = null;
    for (const [id, entry] of Object.entries(book)) {
      if (entry.locked_until != null && entry.locked_until > cap) {
        cut ??= { ...book };
        cut[id] = { ...entry, locked_until: cap };
      }
    }
    if (!cut) return book;
    await this.store.setMeta(META.pinAttempts, cut);
    return cut;
  }

  /** When the lock ends, or null if this person may try. An ended lock gives a fresh set of tries. */
  lockEnd(book: Book, id: string): number | null {
    const until = book[id]?.locked_until;
    if (until == null) return null;
    return until - this.now() <= 0 ? null : until;
  }

  async lockedUntil(id: string): Promise<number | null> {
    return this.lockEnd(await this.read(), id);
  }

  /** Lock end per person, for the list; only people who are locked now. */
  async locks(): Promise<Record<string, number>> {
    const book = await this.read();
    const out: Record<string, number> = {};
    for (const id of Object.keys(book)) {
      const end = this.lockEnd(book, id);
      if (end !== null) out[id] = end;
    }
    return out;
  }

  /** One more wrong PIN. Call only for a person who is not locked. */
  async fail(id: string): Promise<Failure> {
    const book = await this.read();
    const had = book[id];
    // Counts from before a finished lock are forgotten.
    const base = had && (had.locked_until === null || this.lockEnd(book, id) !== null) ? had.fails : 0;
    const fails = base + 1;
    if (fails >= this.policy.maxAttempts) {
      const until = this.now() + this.policy.lockMs;
      await this.store.setMeta(META.pinAttempts, { ...book, [id]: { fails: 0, locked_until: until } });
      return { locked_until: until };
    }
    await this.store.setMeta(META.pinAttempts, { ...book, [id]: { fails, locked_until: null } });
    return { remaining: this.policy.maxAttempts - fails };
  }

  async reset(id: string): Promise<void> {
    const book = await this.read();
    if (!(id in book)) return;
    const { [id]: _gone, ...rest } = book;
    await this.store.setMeta(META.pinAttempts, rest);
  }

  /** Tries left before the lock, for the message under the keypad. */
  async remaining(id: string): Promise<number> {
    const book = await this.read();
    if (this.lockEnd(book, id) !== null) return 0;
    const e = book[id];
    return this.policy.maxAttempts - (e && e.locked_until === null ? e.fails : 0);
  }
}

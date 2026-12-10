import { describe, expect, test } from "bun:test";
import { IDLE_MS, IdleLock } from "./idle";

/** A fake clock with timers, so ten minutes pass in no time. */
function clock() {
  let t = 0;
  let next = 1;
  const timers = new Map<number, { at: number; fn: () => void }>();
  return {
    now: () => t,
    setTimer: (fn: () => void, ms: number) => {
      const id = next++;
      timers.set(id, { at: t + ms, fn });
      return id;
    },
    clearTimer: (id: unknown) => void timers.delete(id as number),
    async advance(ms: number) {
      const end = t + ms;
      for (;;) {
        const due = [...timers.entries()].filter(([, x]) => x.at <= end).sort((a, b) => a[1].at - b[1].at)[0];
        if (!due) break;
        timers.delete(due[0]);
        t = due[1].at;
        due[1].fn();
        await Promise.resolve();
        await Promise.resolve();
      }
      t = end;
    },
  };
}

describe("IdleLock", () => {
  test("the default is ten minutes", () => {
    expect(IDLE_MS).toBe(600_000);
  });

  test("locks after ten quiet minutes, not before", async () => {
    const c = clock();
    let locks = 0;
    const idle = new IdleLock({
      ...c,
      onIdle: () => {
        locks++;
        return true;
      },
    });
    idle.start();
    await c.advance(IDLE_MS - 1_000);
    expect(locks).toBe(0);
    await c.advance(1_000);
    expect(locks).toBe(1);
  });

  test("a touch starts the ten minutes again", async () => {
    const c = clock();
    let locks = 0;
    const idle = new IdleLock({
      ...c,
      onIdle: () => {
        locks++;
        return true;
      },
    });
    idle.start();
    await c.advance(9 * 60_000);
    idle.touch();
    await c.advance(9 * 60_000);
    expect(locks).toBe(0);
    await c.advance(60_000);
    expect(locks).toBe(1);
  });

  test("when it cannot lock (payment open) it looks again after another quiet period", async () => {
    const c = clock();
    let answers = [false, true];
    let calls = 0;
    const idle = new IdleLock({ ...c, onIdle: () => answers[calls++] });
    idle.start();
    await c.advance(IDLE_MS);
    expect(calls).toBe(1);
    await c.advance(IDLE_MS - 1);
    expect(calls).toBe(1);
    await c.advance(1);
    expect(calls).toBe(2);
    answers = [];
  });

  test("a stopped lock never fires, and a lock that fired is stopped", async () => {
    const c = clock();
    let locks = 0;
    const idle = new IdleLock({
      ...c,
      onIdle: () => {
        locks++;
        return true;
      },
    });
    idle.start();
    idle.stop();
    await c.advance(3 * IDLE_MS);
    expect(locks).toBe(0);
    idle.start();
    await c.advance(IDLE_MS);
    await c.advance(3 * IDLE_MS);
    expect(locks).toBe(1);
  });

  test("a failing lock is tried again later and does not throw", async () => {
    const c = clock();
    let calls = 0;
    const idle = new IdleLock({
      ...c,
      onIdle: () => {
        calls++;
        throw new Error("disk");
      },
    });
    idle.start();
    await c.advance(IDLE_MS);
    await c.advance(IDLE_MS);
    expect(calls).toBe(2);
  });
});

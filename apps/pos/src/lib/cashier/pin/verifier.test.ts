import { describe, expect, test } from "bun:test";
import type { PinCheck } from "./argon";
import { checkPin } from "./argon";
import { inlineVerifier } from "./inline";
import { makePhc } from "./make";
import { type WorkerLike, workerVerifier } from "./verifier";

const phc = makePhc("2468", { m: 64, t: 1, p: 1 });

/** A worker that answers like the real one, on the next tick. */
function fakeWorker(log: string[]): WorkerLike {
  const w: WorkerLike = {
    onmessage: null,
    onerror: null,
    postMessage(msg) {
      log.push(`post:${msg.id}`);
      queueMicrotask(() => w.onmessage?.({ data: { id: msg.id, result: checkPin(msg.pin, msg.phc) } }));
    },
    terminate() {
      log.push("terminate");
    },
  };
  return w;
}

describe("inlineVerifier", () => {
  test("answers match and mismatch", async () => {
    expect(await inlineVerifier.check("2468", phc)).toBe("match");
    expect(await inlineVerifier.check("0000", phc)).toBe("mismatch");
  });
});

describe("workerVerifier", () => {
  test("sends the check to the worker and returns its answer; one worker serves all calls", async () => {
    const log: string[] = [];
    let made = 0;
    const v = workerVerifier(() => {
      made++;
      return fakeWorker(log);
    });
    const answers = await Promise.all([v.check("2468", phc), v.check("1111", phc), v.check("2468", phc)]);
    const want: PinCheck[] = ["match", "mismatch", "match"];
    expect(Array.from(answers)).toEqual(want);
    expect(made).toBe(1);
    expect(log.filter((l) => l.startsWith("post")).length).toBe(3);
  });

  test("a worker that cannot be made falls back to the main thread", async () => {
    const v = workerVerifier(() => {
      throw new Error("no Worker here");
    }, inlineVerifier);
    expect(await v.check("2468", phc)).toBe("match");
    expect(await v.check("9999", phc)).toBe("mismatch");
  });

  test("a worker that fails while a check waits: that check and the next ones still get a true answer", async () => {
    const log: string[] = [];
    let made = 0;
    const v = workerVerifier(() => {
      made++;
      const w = fakeWorker(log);
      w.postMessage = () => queueMicrotask(() => w.onerror?.(new Error("script failed to load")));
      return w;
    }, inlineVerifier);
    expect(await v.check("2468", phc)).toBe("match");
    expect(await v.check("0000", phc)).toBe("mismatch");
    expect(made).toBe(2); // each check makes a new worker; the dead one is not reused
    expect(log).toContain("terminate");
  });
});

describe("workerVerifier without a fallback (the app)", () => {
  test("a worker that cannot start rejects, so the login can say 'unavailable'", async () => {
    const v = workerVerifier(() => {
      throw new Error("no Worker here");
    });
    await expect(v.check("2468", phc)).rejects.toThrow();
  });

  test("a worker that dies while a check waits rejects that check", async () => {
    const v = workerVerifier(() => {
      const w = fakeWorker([]);
      w.postMessage = () => queueMicrotask(() => w.onerror?.(new Error("boom")));
      return w;
    });
    await expect(v.check("2468", phc)).rejects.toThrow();
  });

  test("after a worker died, the next check makes a new worker and is answered (the 'Coba lagi' button)", async () => {
    let made = 0;
    const v = workerVerifier(() => {
      made++;
      const w = fakeWorker([]);
      // Only the first worker dies (out of memory in the middle of argon2); the second one is healthy.
      if (made === 1) w.postMessage = () => queueMicrotask(() => w.onerror?.(new Error("out of memory")));
      return w;
    });
    await expect(v.check("2468", phc)).rejects.toThrow();
    expect(await v.check("2468", phc)).toBe("match");
    expect(await v.check("0000", phc)).toBe("mismatch");
    expect(made).toBe(2);
  });

  test("a late error from a worker that was already replaced does not kill the new one", async () => {
    const made: WorkerLike[] = [];
    const v = workerVerifier(() => {
      const w = fakeWorker([]);
      if (made.length === 0) w.postMessage = () => queueMicrotask(() => w.onerror?.(new Error("boom")));
      made.push(w);
      return w;
    });
    await expect(v.check("2468", phc)).rejects.toThrow();
    expect(await v.check("2468", phc)).toBe("match");
    made[0].onerror?.(new Error("late")); // the dead worker reports once more
    expect(await v.check("2468", phc)).toBe("match");
    expect(made.length).toBe(2);
  });
});

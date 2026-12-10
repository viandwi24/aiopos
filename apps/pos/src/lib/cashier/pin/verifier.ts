// What the PIN login needs to check a PIN: one async function. The app gives it a Web Worker; tests give it the
// check itself. Swap the implementation (native plugin on Android, another library) without touching the screens.

import type { PinCheck } from "./argon";

export interface PinVerifier {
  check(pin: string, phc: string): Promise<PinCheck>;
}

/** The part of `Worker` that is used, so a test can stand in for it. */
export interface WorkerLike {
  postMessage(message: { id: number; pin: string; phc: string }): void;
  terminate(): void;
  onmessage: ((event: { data: { id: number; result: PinCheck } }) => void) | null;
  onerror: ((event: unknown) => void) | null;
}

/**
 * Runs checks in a worker made on first use. If the worker cannot start or dies, the check goes to `fallback`
 * (same thread, tests). The app gives no fallback: argon2 on the main thread would add its code to the main
 * bundle (bundle budget) and freeze the screen, so the login says "unavailable" and the person tries again.
 * A worker that dies is dropped and the next check makes a new one; only a device that cannot create a worker
 * at all stays without.
 */
export function workerVerifier(create: () => WorkerLike, fallback?: PinVerifier): PinVerifier {
  let worker: WorkerLike | null = null;
  let broken = false;
  let next = 0;
  const waiting = new Map<number, (r: PinCheck | "worker_failed") => void>();

  function fail(dead: WorkerLike): void {
    if (worker !== dead) return; // a late error from a worker that was already replaced
    // Not `broken`: a worker that died (memory, a failed load) is made again by the next check, so "Coba lagi" works.
    worker?.terminate();
    worker = null;
    // Each waiting call repeats its check on the main thread; every caller still gets exactly one answer.
    for (const done of waiting.values()) done("worker_failed");
    waiting.clear();
  }

  async function fallbackCheck(pin: string, phc: string): Promise<PinCheck> {
    if (!fallback) throw new Error("PIN worker unavailable");
    return fallback.check(pin, phc);
  }

  function start(): WorkerLike | null {
    if (broken) return null;
    if (worker) return worker;
    try {
      const w = create();
      w.onmessage = (e) => {
        const done = waiting.get(e.data.id);
        if (done) {
          waiting.delete(e.data.id);
          done(e.data.result);
        }
      };
      w.onerror = () => fail(w);
      worker = w;
      return w;
    } catch {
      broken = true; // this device cannot make a worker at all; trying again will not change that
      return null;
    }
  }

  return {
    async check(pin, phc) {
      const w = start();
      if (!w) return fallbackCheck(pin, phc);
      const id = ++next;
      const answer = await new Promise<PinCheck | "worker_failed">((resolve) => {
        waiting.set(id, resolve);
        try {
          w.postMessage({ id, pin, phc });
        } catch {
          waiting.delete(id);
          fail(w);
          resolve("worker_failed");
        }
      });
      return answer === "worker_failed" ? fallbackCheck(pin, phc) : answer;
    },
  };
}

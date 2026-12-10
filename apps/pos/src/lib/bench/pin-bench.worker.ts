// Runs in a Web Worker so the page stays responsive, like the real PIN check will.
// One warm-up call makes the dummy hash (and warms up the engine); then `runs` timed checks that
// recompute the hash and compare it with the dummy, like a real PIN verification does.
import { argon2id } from "@noble/hashes/argon2.js";
import { DUMMY_INPUT, DUMMY_SALT, PIN_ARGON, sameBytes, type WorkerIn, type WorkerOut } from "./pin-bench";

const post = (message: WorkerOut): void => postMessage(message);

self.onmessage = (event: MessageEvent<WorkerIn>) => {
  if (event.data.type !== "run") return;
  try {
    const t0 = performance.now();
    const expected = argon2id(DUMMY_INPUT, DUMMY_SALT, PIN_ARGON);
    const warmupMs = performance.now() - t0;
    const timesMs: number[] = [];
    let correct = true;
    for (let i = 0; i < event.data.runs; i++) {
      const start = performance.now();
      const got = argon2id(DUMMY_INPUT, DUMMY_SALT, PIN_ARGON);
      timesMs.push(performance.now() - start);
      correct = correct && sameBytes(got, expected);
      post({ type: "progress", done: i + 1, total: event.data.runs });
    }
    post({ type: "done", timesMs, correct, warmupMs });
  } catch (error) {
    post({ type: "error", message: error instanceof Error ? error.message : String(error) });
  }
};

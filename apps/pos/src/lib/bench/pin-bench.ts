// What the hidden benchmark page (/bench/pin) measures: one PIN check on this device, with the same argon2id
// cost as a real staff PIN hash. Only dummy data: no PIN, no staff, no network, no store.
//
// Keep the cost equal to `PINArgon` in apps/api/internal/platform/auth/password.go (m = 8 MiB, t = 2, p = 1).

export const PIN_ARGON = { m: 8 * 1024, t: 2, p: 1, dkLen: 32 } as const;
export const RUNS = 20;

/** Not a PIN. Argon2 takes the same time for any input length, so a fixed dummy text is enough. */
export const DUMMY_INPUT = "bench-dummy-input";
export const DUMMY_SALT = Uint8Array.from({ length: 16 }, (_, i) => i + 1);

export type WorkerIn = { type: "run"; runs: number };
export type WorkerOut =
  | { type: "progress"; done: number; total: number }
  | { type: "done"; timesMs: number[]; correct: boolean; warmupMs: number }
  | { type: "error"; message: string };

export function sameBytes(a: Uint8Array, b: Uint8Array): boolean {
  if (a.length !== b.length) return false;
  let diff = 0;
  for (let i = 0; i < a.length; i++) diff |= (a[i] as number) ^ (b[i] as number);
  return diff === 0;
}

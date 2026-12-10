// Reads a PHC argon2id string (`$argon2id$v=19$m=8192,t=2,p=1$<salt>$<hash>`, base64 without padding), as
// the server writes it (apps/api/internal/platform/auth/password.go, docs/architecture/offline-sync.md §2).
// The tablet verifies with the numbers it reads, so it also refuses numbers it should not trust: a corrupt
// or hostile row must not make a 3 GB tablet allocate gigabytes or spin for minutes (the server has the same guard).

export interface ArgonHash {
  /** Memory in KiB. */
  m: number;
  /** Passes. */
  t: number;
  /** Lanes. */
  p: number;
  salt: Uint8Array;
  hash: Uint8Array;
}

/** What this device accepts. The server writes m=8192 (8 MiB), t=2, p=1; these leave room to raise it later. */
export const LIMITS = {
  maxMemoryKiB: 65_536,
  maxPasses: 10,
  maxLanes: 4,
  saltBytes: [8, 64],
  hashBytes: [16, 64],
} as const;

function fromBase64(text: string): Uint8Array | null {
  if (!/^[A-Za-z0-9+/]+$/.test(text) || text.length % 4 === 1) return null;
  try {
    const bin = atob(text + "=".repeat((4 - (text.length % 4)) % 4));
    return Uint8Array.from(bin, (c) => c.charCodeAt(0));
  } catch {
    return null;
  }
}

const within = (n: number, [lo, hi]: readonly [number, number] | readonly number[]): boolean =>
  n >= lo && n <= hi;

/** The numbers and bytes of a usable hash, or null for anything else (never throws). */
export function parsePhc(phc: unknown): ArgonHash | null {
  if (typeof phc !== "string") return null;
  const parts = phc.split("$");
  if (parts.length !== 6 || parts[0] !== "" || parts[1] !== "argon2id" || parts[2] !== "v=19") return null;
  const cost = /^m=(\d{1,9}),t=(\d{1,4}),p=(\d{1,3})$/.exec(parts[3]);
  if (!cost) return null;
  const [m, t, p] = [Number(cost[1]), Number(cost[2]), Number(cost[3])];
  if (m < 8 * p || m > LIMITS.maxMemoryKiB || t < 1 || t > LIMITS.maxPasses || p < 1 || p > LIMITS.maxLanes) {
    return null;
  }
  const salt = fromBase64(parts[4]);
  const hash = fromBase64(parts[5]);
  if (!salt || !hash || !within(salt.length, LIMITS.saltBytes) || !within(hash.length, LIMITS.hashBytes)) {
    return null;
  }
  return { m, t, p, salt, hash };
}

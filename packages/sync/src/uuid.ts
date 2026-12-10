// UUIDv7 (RFC 9562) made on the device when data is born (ADR-0004). The same id is the idempotency
// key at sync, so a resend never makes a duplicate.
//
// Layout: 48-bit unix ms | 4-bit version 7 | 12-bit counter | 2-bit variant | 62 random bits.
// The 12-bit counter keeps ids from one device strictly increasing inside one millisecond, and when the
// clock goes backwards the last timestamp is kept, so order of creation always equals order of the ids.

function hex(bytes: Uint8Array): string {
  const h = Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("");
  return `${h.slice(0, 8)}-${h.slice(8, 12)}-${h.slice(12, 16)}-${h.slice(16, 20)}-${h.slice(20)}`;
}

/** A generator with its own clock state. Tests use one each; the app uses the shared `uuidv7`. */
export function createUuidv7(): (now?: number) => string {
  let lastMs = -1;
  let counter = 0;
  return (now: number = Date.now()): string => {
    let ms = Math.max(now, lastMs);
    if (ms === lastMs) {
      counter += 1;
      if (counter > 0xfff) {
        // 4096 ids in one ms: borrow the next millisecond rather than wrap.
        ms += 1;
        counter = 0;
      }
    } else {
      counter = 0;
    }
    lastMs = ms;

    const bytes = new Uint8Array(16);
    crypto.getRandomValues(bytes);
    // 48-bit timestamp, big endian (ms is below 2^53, so use division, not 32-bit shifts).
    const hi = Math.floor(ms / 0x1_0000_0000);
    const lo = ms >>> 0;
    bytes[0] = (hi >>> 8) & 0xff;
    bytes[1] = hi & 0xff;
    bytes[2] = (lo >>> 24) & 0xff;
    bytes[3] = (lo >>> 16) & 0xff;
    bytes[4] = (lo >>> 8) & 0xff;
    bytes[5] = lo & 0xff;
    bytes[6] = 0x70 | ((counter >>> 8) & 0x0f);
    bytes[7] = counter & 0xff;
    bytes[8] = ((bytes[8] ?? 0) & 0x3f) | 0x80;
    return hex(bytes);
  };
}

export const uuidv7 = createUuidv7();

/** The creation time (ms since epoch) stored in a UUIDv7. */
export function uuidv7Time(id: string): number {
  const h = id.replace(/-/g, "").slice(0, 12);
  return Number.parseInt(h, 16);
}

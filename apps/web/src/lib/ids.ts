// UUIDv7 (RFC 9562) for things this app creates (AGENTS.md hard rule 4: the client makes the id, the
// server keeps it). The same id doubles as the Idempotency-Key, so a retry never makes a second one.
// Layout: 48-bit unix ms | version 7 | 12 random bits | variant | 62 random bits. The web app creates few
// ids (a business, an outlet), so it needs no per-millisecond counter like the cashier's generator.

function hex(bytes: Uint8Array): string {
  const h = Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("");
  return `${h.slice(0, 8)}-${h.slice(8, 12)}-${h.slice(12, 16)}-${h.slice(16, 20)}-${h.slice(20)}`;
}

export function uuidv7(now: number = Date.now()): string {
  const bytes = new Uint8Array(16);
  crypto.getRandomValues(bytes);
  const hi = Math.floor(now / 0x1_0000_0000);
  const lo = now >>> 0;
  bytes[0] = (hi >>> 8) & 0xff;
  bytes[1] = hi & 0xff;
  bytes[2] = (lo >>> 24) & 0xff;
  bytes[3] = (lo >>> 16) & 0xff;
  bytes[4] = (lo >>> 8) & 0xff;
  bytes[5] = lo & 0xff;
  bytes[6] = 0x70 | ((bytes[6] ?? 0) & 0x0f);
  bytes[8] = ((bytes[8] ?? 0) & 0x3f) | 0x80;
  return hex(bytes);
}

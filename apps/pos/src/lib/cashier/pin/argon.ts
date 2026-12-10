// Checks a PIN against a stored argon2id hash. Synchronous and CPU heavy (about 60 ms on a laptop, more on a
// cheap tablet), so the app runs it inside a Web Worker (worker.ts); tests and the fallback call it directly.
// The library is @noble/hashes (RFC 9106 conformance is tested in argon.test.ts). Only this file knows it,
// so another implementation (a native plugin on Android) replaces it without touching the screens.

import { argon2id } from "@noble/hashes/argon2.js";
import { parsePhc } from "./phc";

/** `invalid`: the stored hash is not one this device accepts (it says nothing about the PIN). */
export type PinCheck = "match" | "mismatch" | "invalid";

function sameBytes(a: Uint8Array, b: Uint8Array): boolean {
  if (a.length !== b.length) return false;
  let diff = 0;
  for (let i = 0; i < a.length; i++) diff |= a[i] ^ b[i];
  return diff === 0;
}

export function checkPin(pin: string, phc: string): PinCheck {
  const h = parsePhc(phc);
  if (!h) return "invalid";
  const got = argon2id(new TextEncoder().encode(pin), h.salt, {
    m: h.m,
    t: h.t,
    p: h.p,
    dkLen: h.hash.length,
    maxmem: h.m * 1024 + 4 * 1024 * 1024,
  });
  return sameBytes(got, h.hash) ? "match" : "mismatch";
}

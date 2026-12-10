// Makes a PHC argon2id string the way the server does. Only for tests and the demo build: real PINs are hashed
// by the server (CORE-05 rule 8) and the tablet never makes a hash.

import { argon2id } from "@noble/hashes/argon2.js";

export interface HashParams {
  m: number;
  t: number;
  p: number;
}

/** What the server writes for staff PINs (`auth.PINArgon`). */
export const SERVER_PIN_PARAMS: HashParams = { m: 8 * 1024, t: 2, p: 1 };

const b64 = (bytes: Uint8Array): string => btoa(String.fromCharCode(...bytes)).replace(/=+$/, "");

export function makePhc(
  pin: string,
  params: HashParams = SERVER_PIN_PARAMS,
  salt: Uint8Array = crypto.getRandomValues(new Uint8Array(16)),
): string {
  const key = argon2id(new TextEncoder().encode(pin), salt, { ...params, dkLen: 32 });
  return `$argon2id$v=19$m=${params.m},t=${params.t},p=${params.p}$${b64(salt)}$${b64(key)}`;
}

// The member card QR (PAR-23, docs/specs/customers.md). The QR carries `member:` + a random token; the server keeps
// only its SHA-256 and sends that hash with each customer (`member_hash`), so a scan is matched here, offline, and
// the till picks the customer through the same path as the customer picker. The token is never stored on the tablet.

import type { Customer } from "./customers";

/** Starts the text of a member card QR; a product barcode never does. */
export const MEMBER_PREFIX = "member:";

/** The token of a scanned code, or null when the code is not a member card. */
export function memberToken(code: string): string | null {
  const c = code.trim();
  if (!c.startsWith(MEMBER_PREFIX)) return null;
  const token = c.slice(MEMBER_PREFIX.length);
  return /^[A-Za-z0-9_-]{16,64}$/.test(token) ? token : null;
}

/** SHA-256 of the token as lowercase hex, the form the server stores. */
export async function memberHash(token: string): Promise<string> {
  const bytes = new TextEncoder().encode(token);
  const digest = await crypto.subtle.digest("SHA-256", bytes);
  return Array.from(new Uint8Array(digest), (b) => b.toString(16).padStart(2, "0")).join("");
}

/** The customer whose card hash this is, or null (a replaced card, or a customer this tablet does not hold). */
export function findByMemberHash(customers: ReadonlyArray<Customer>, hash: string): Customer | null {
  return customers.find((c) => c.member_hash === hash) ?? null;
}

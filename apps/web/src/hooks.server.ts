import type { Handle } from "@sveltejs/kit/hooks";
import { PUBLIC_API_URL } from "$app/env/public";

// The digital receipt (P-01, CORE-22) renders in the browser, so its load function cannot set headers. The
// document that carries the token in its URL is still never indexed, cached or sent on as a Referer.
// The QR order page (MOD-04, /pesan/<token>) and the promo consent page (MOD-10, /promo/<token>) have the same
// token-in-the-URL shape and get the same headers.
const RECEIPT_PATH = /^\/(struk|pesan|promo)\/[^/]+\/?$/;

// Content policy of security.md section 2 (XSS in admin). Report-only on purpose: SvelteKit writes an
// inline bootstrap script, so enforcing needs nonces (kit csp) tested on every screen first. The browser
// console lists what an enforced policy would block; turn it into `content-security-policy` after a clean pass.
const CSP_REPORT_ONLY = [
  "default-src 'self'",
  "script-src 'self' 'unsafe-inline'",
  "style-src 'self' 'unsafe-inline'",
  "img-src 'self' data: blob:",
  `connect-src 'self' ${PUBLIC_API_URL}`,
  "object-src 'none'",
  "base-uri 'self'",
  "form-action 'self'",
  "frame-ancestors 'none'",
].join("; ");

export const handle: Handle = async ({ event, resolve }) => {
  const response = await resolve(event);
  response.headers.set("x-content-type-options", "nosniff");
  response.headers.set("x-frame-options", "DENY");
  response.headers.set("permissions-policy", "camera=(), microphone=(), geolocation=()");
  response.headers.set("content-security-policy-report-only", CSP_REPORT_ONLY);
  if (event.url.protocol === "https:") response.headers.set("strict-transport-security", "max-age=31536000");
  if (RECEIPT_PATH.test(event.url.pathname)) {
    response.headers.set("x-robots-tag", "noindex, nofollow");
    response.headers.set("cache-control", "no-store");
    response.headers.set("referrer-policy", "no-referrer");
  }
  return response;
};

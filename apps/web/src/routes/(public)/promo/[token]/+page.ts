// Promo consent page (MOD-10): no sign-in, the signed token in the URL is the only key. Rendered in the browser so the
// API's per-address limit counts the customer's own phone. No cookie is sent and the Referer is dropped, so the token
// never travels beyond the API call that needs it. noindex / no-store headers come from src/hooks.server.ts.
export const ssr = false;

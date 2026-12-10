// Digital receipt (P-01, CORE-22): no sign-in, the random token in the URL is the only key. Rendered in the
// browser: each shopper's phone calls the API itself, so the API's per-IP limit (60 per minute) counts that
// phone, not the web server that would otherwise send every request from one address. No cookie is sent and
// the Referer is dropped, so the token never travels beyond the API call that needs it. The document itself
// gets noindex / no-store / no-referrer headers from src/hooks.server.ts.
import { createApiClient } from "@pos/contracts";
import { loadPublicReceipt, type ReceiptLoad } from "#lib/receipts/view.js";
import { PUBLIC_API_URL } from "$app/env/public";
import type { PageLoad } from "./$types";

export const ssr = false;

export const load: PageLoad = ({ params, fetch }) => {
  const client = createApiClient(`${PUBLIC_API_URL}/v1`, {
    fetch,
    credentials: "omit",
    referrerPolicy: "no-referrer",
  });
  // Not awaited: the page shows its loading state while the receipt is on its way.
  const result: Promise<ReceiptLoad> = loadPublicReceipt(client, params.token);
  return { result, token: params.token };
};

// Order from the table (MOD-04, fnb.qr_order): no sign-in, the random token of the QR is the only key. Rendered in the
// browser like the digital receipt: each guest's phone calls the API itself, so the API's per-address limits count
// that phone. No cookie is sent and the Referer is dropped, so the token never travels beyond the API call that
// needs it. The document gets noindex / no-store / no-referrer headers from src/hooks.server.ts.
import { createApiClient } from "@pos/contracts";
import { loadMenu, type MenuLoad } from "#lib/qr-order/view.js";
import { PUBLIC_API_URL } from "$app/env/public";
import type { PageLoad } from "./$types";

export const ssr = false;

export const load: PageLoad = ({ params, fetch }) => {
  const client = createApiClient(`${PUBLIC_API_URL}/v1`, {
    fetch,
    credentials: "omit",
    referrerPolicy: "no-referrer",
  });
  // Not awaited: the page shows its loading state while the menu is on its way.
  const result: Promise<MenuLoad> = loadMenu(client, params.token);
  return { token: params.token, result, client };
};

// Tracking of an online shop order (PAR-18): the random token the buyer's browser made is the only key. No sign-in, no
// cookie, no Referer; the order never shows the buyer's name, phone or address.
import { createApiClient } from "@pos/contracts";
import { ShopApi } from "#lib/storefront/api.js";
import { PUBLIC_API_URL } from "$app/env/public";
import type { PageLoad } from "./$types";

export const ssr = false;

export const load: PageLoad = ({ params, fetch }) => {
  const api = new ShopApi(
    createApiClient(`${PUBLIC_API_URL}/v1`, { fetch, credentials: "omit", referrerPolicy: "no-referrer" }),
  );
  return { token: params.token, api, result: api.track(params.token) };
};

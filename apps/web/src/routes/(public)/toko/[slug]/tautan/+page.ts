// The link page of the online shop (PAR-18, sales.storefront): no sign-in, the slug is the address. Rendered in the browser, like the
// digital receipt, so the API's per-address limits count the buyer's phone. No cookie, no Referer. The document gets
// noindex / no-store headers from src/hooks.server.ts.
import { createApiClient } from "@pos/contracts";
import { ShopApi } from "#lib/storefront/api.js";
import { PUBLIC_API_URL } from "$app/env/public";
import type { PageLoad } from "./$types";

export const ssr = false;

export const load: PageLoad = ({ params, fetch }) => {
  const api = new ShopApi(
    createApiClient(`${PUBLIC_API_URL}/v1`, { fetch, credentials: "omit", referrerPolicy: "no-referrer" }),
  );
  return { slug: params.slug, api, result: api.links(params.slug) };
};

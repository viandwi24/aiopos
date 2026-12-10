import { type ApiClient, createApiClient } from "@pos/contracts";
import { PUBLIC_API_URL } from "$app/env/public";
import { session } from "./session.svelte.js";

const METHODS_WITHOUT_BODY = new Set(["GET", "HEAD", "OPTIONS"]);

/** The one API client of this app: cookie session, plus the CSRF header on every change. */
export function makeApiClient(baseUrl = `${PUBLIC_API_URL}/v1`, fetchImpl?: typeof fetch): ApiClient {
  const client = createApiClient(baseUrl, {
    credentials: "include",
    ...(fetchImpl ? { fetch: fetchImpl } : {}),
  });
  client.use({
    onRequest({ request }) {
      if (!METHODS_WITHOUT_BODY.has(request.method) && session.csrf)
        request.headers.set("X-CSRF-Token", session.csrf);
      return request;
    },
  });
  return client;
}

import { redirect } from "@sveltejs/kit";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { AuthApi } from "#lib/auth/api.js";
import { problemText } from "#lib/catalog/errors.js";

// The back office talks to the API with the signed-in cookie, so it renders in the browser only.
export const ssr = false;

/**
 * Asks the API who is signed in on every full page load. Signed out goes to the sign-in page; an account
 * without any business yet goes to "Buat usaha" (CORE-01), since every admin screen lives inside one.
 */
export async function load({ url }: { url: URL }) {
  const result = await new AuthApi(makeApiClient()).session();
  if (result.ok) {
    session.apply(result.data);
    if (result.data.businesses.length === 0) redirect(307, "/mulai");
    return { failure: null };
  }
  if (result.problem.status === 401) {
    session.clear();
    redirect(307, `/masuk?next=${encodeURIComponent(url.pathname + url.search)}`);
  }
  return { failure: problemText(result.problem) };
}

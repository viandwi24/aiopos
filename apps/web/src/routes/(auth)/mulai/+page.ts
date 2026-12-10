import { redirect } from "@sveltejs/kit";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { AuthApi } from "#lib/auth/api.js";
import { problemText } from "#lib/catalog/errors.js";

// Creating a business sends the session cookie, so this page renders in the browser only.
export const ssr = false;

/**
 * "Buat usaha" needs a verified, signed-in account (the session only exists after the code, CORE-01).
 * An account that already has a business comes here only on purpose ("Tambah usaha", `?baru=1`).
 */
export async function load({ url }: { url: URL }) {
  const result = await new AuthApi(makeApiClient()).session();
  if (!result.ok) {
    if (result.problem.status === 401) {
      session.clear();
      redirect(307, `/masuk?next=${encodeURIComponent("/mulai")}`);
    }
    return { failure: problemText(result.problem), first: true };
  }
  session.apply(result.data);
  const first = result.data.businesses.length === 0;
  if (!first && url.searchParams.get("baru") !== "1") redirect(307, "/admin");
  return { failure: null, first };
}

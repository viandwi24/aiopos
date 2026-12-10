// The one place the build-time API address is read. Everything else takes a base URL as a parameter,
// so tests and the e2e fake need no SvelteKit.
import { PUBLIC_API_URL } from "$app/env/public";

/** API root including `/v1`, for `createApiClient`. */
export const API_BASE_URL = `${PUBLIC_API_URL}/v1`;

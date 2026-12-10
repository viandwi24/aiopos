// The one place the build-time web address is read (digital receipt links, CORE-22). Everything else takes it
// as a parameter, so tests need no SvelteKit.
import { PUBLIC_WEB_URL } from "$app/env/public";

/** Origin of apps/web without a trailing slash; receipt links are `${WEB_BASE_URL}/struk/{token}`. */
export const WEB_BASE_URL: string = PUBLIC_WEB_URL;

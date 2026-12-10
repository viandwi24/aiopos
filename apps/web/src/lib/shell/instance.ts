import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { BusinessStore } from "./business.svelte.js";

/** The one business-detail state of the admin: the layout loads it, screens read it. */
export const businessStore = new BusinessStore(makeApiClient, () => session.businessId);

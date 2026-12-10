import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { BillingApi } from "./api.js";
import { BillingStore } from "./store.svelte.js";

/** The one Langganan state of the admin: the screen and the trial banner read it. */
export const billingStore = new BillingStore(() => new BillingApi(makeApiClient(), () => session.businessId));

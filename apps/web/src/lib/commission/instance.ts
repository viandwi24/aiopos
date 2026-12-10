import { makeApiClient } from "../api/client.js";
import { session } from "../api/session.svelte.js";
import { CommissionApi } from "./api.js";

/** The one client of the module's admin pages. */
export const commissionApi = new CommissionApi(makeApiClient(), () => session.businessId);

import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { registry } from "#lib/modules.js";
import { PlatformApi } from "./api.js";
import { ModulesStore } from "./modules.svelte.js";

/** The one module state of the admin: the layout loads it, the Modul screen changes it. */
export const modulesStore = new ModulesStore(
  registry,
  () => new PlatformApi(makeApiClient(), () => session.businessId),
);

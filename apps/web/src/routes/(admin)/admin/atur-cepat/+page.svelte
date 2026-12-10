<script lang="ts">
// CORE-37 "Atur cepat toko": the quick-setup wizard. `?dari=` says where the owner came from (analytics only):
// daftar (after sign-up), banner (home), pengaturan, modul.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { messages } from "#lib";
import { session } from "#lib/api/session.svelte.js";
import type { Source } from "#lib/onboarding/setup/state.svelte.js";
import Wizard from "#lib/onboarding/setup/ui/wizard.svelte";
import { page } from "$app/state";

const FROM: Record<string, Source> = {
  daftar: "register",
  banner: "banner",
  pengaturan: "settings",
  modul: "modules",
};
const source = FROM[page.url.searchParams.get("dari") ?? ""] ?? "banner";
</script>

{#if session.can("settings.manage")}
  <Wizard {source} />
{:else}
  <main class="mx-auto max-w-3xl">
    <Alert variant="destructive" role="alert"><AlertDescription>{messages.setupUi.noAccess}</AlertDescription></Alert>
  </main>
{/if}

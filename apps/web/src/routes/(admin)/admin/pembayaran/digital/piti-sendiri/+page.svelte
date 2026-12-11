<script lang="ts">
// Piti milik sendiri (module payments.piti_own, CORE-38): the owner's own Piti keys, the webhook address and the
// connection test. Owner only; with the module off the screen explains it and links to the modules page.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { messages } from "#lib";
import { session } from "#lib/api/session.svelte.js";
import OwnPanel from "#lib/piti/own-panel.svelte";
import PageHeader from "#lib/ui/page-header.svelte";

const m = messages.piti;
const allowed = $derived(session.can("settings.manage"));
</script>

<svelte:head>
  <title>{m.own.title}</title>
</svelte:head>

<main class="grid max-w-3xl gap-[14px]">
  <PageHeader title={m.own.title} lead={m.own.lead} eyebrow={m.title} />
  {#if !allowed}
    <Alert data-testid="piti-forbidden"><AlertDescription>{m.forbidden}</AlertDescription></Alert>
  {:else}
    <OwnPanel />
  {/if}
</main>

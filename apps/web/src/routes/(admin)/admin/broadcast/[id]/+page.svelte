<script lang="ts">
// One campaign: its message, the counts by status and the recipients (MOD-10 results).
import ArrowLeftIcon from "phosphor-svelte/lib/ArrowLeft";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { BroadcastApi } from "#lib/broadcast/api.js";
import Results from "#lib/broadcast/results.svelte";
import PageHeader from "#lib/ui/page-header.svelte";
import { page } from "$app/state";

const m = messages.broadcast;
const api = new BroadcastApi(makeApiClient(), () => session.businessId);
const id = $derived(page.params.id ?? "");
</script>

<svelte:head><title>{m.title}</title></svelte:head>

<main class="grid gap-[14px]">
  <a class="inline-flex items-center gap-1 text-[13px] text-brand-text hover:underline" href="/admin/broadcast"><ArrowLeftIcon class="size-3.5" />{m.result.back}</a>
  <PageHeader title={m.title} lead={m.lead} />
  {#key id}<Results {api} {id} />{/key}
</main>

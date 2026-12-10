<script lang="ts">
// Kampanye baru: the three-step wizard (Segmen > Pesan > Kirim). Ends on the results page of the new campaign.

import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { BroadcastApi } from "#lib/broadcast/api.js";
import Wizard from "#lib/broadcast/wizard.svelte";
import PageHeader from "#lib/ui/page-header.svelte";
import { goto } from "$app/navigation";

const m = messages.broadcast;
const api = new BroadcastApi(makeApiClient(), () => session.businessId);
</script>

<svelte:head><title>{m.wizard.title}</title></svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.wizard.title} lead={m.lead} />
  <Wizard {api} ondone={(id: string) => void goto(`/admin/broadcast/${id}`)} />
</main>

<script lang="ts">
// Broadcast WhatsApp (MOD-10): the campaigns with the consent summary, and the settings tab. A new campaign is its
// own page (the three-step wizard).
import { SegmentedControl } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { BroadcastApi, broadcastProblemText } from "#lib/broadcast/api.js";
import CampaignsTab from "#lib/broadcast/campaigns-tab.svelte";
import SettingsTab from "#lib/broadcast/settings-tab.svelte";
import type { ApiProblem } from "#lib/catalog/errors.js";
import PageHeader from "#lib/ui/page-header.svelte";

const m = messages.broadcast;
const api = new BroadcastApi(makeApiClient(), () => session.businessId);

type Tab = "campaigns" | "settings";
let tab = $state<Tab>("campaigns");
let problem = $state<ApiProblem | null>(null);

const canManage = $derived(session.can("broadcast.manage"));
const notActive = $derived(problem?.code === "module_not_active");
const forbidden = $derived(problem?.status === 403);
const options = [
  { value: "campaigns" as const, label: m.tabs.campaigns },
  { value: "settings" as const, label: m.tabs.settings },
];

function onproblem(p: unknown) {
  problem = p as ApiProblem;
}
</script>

<svelte:head><title>{m.title}</title></svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={m.lead} />
  {#if notActive}
    <Alert data-testid="broadcast-not-active"><AlertDescription>{m.notActive} <a class="underline" href="/admin/modul">{m.toModules}</a></AlertDescription></Alert>
  {:else if forbidden}
    <Alert variant="destructive" role="alert"><AlertDescription>{m.forbidden}</AlertDescription></Alert>
  {:else if problem}
    <Alert variant="destructive" role="alert"><AlertDescription>{broadcastProblemText(problem)}</AlertDescription></Alert>
  {:else}
    <div><SegmentedControl size="compact" label={m.tabs.label} {options} value={tab} onchange={(v: Tab) => (tab = v)} testid="broadcast-tabs" /></div>
    {#if tab === "campaigns"}<CampaignsTab {api} {onproblem} />{:else}<SettingsTab {api} {canManage} {onproblem} />{/if}
  {/if}
</main>

<script lang="ts">
// Marketplace (MOD-11): shops with the mapping table and sync status, the orders that came in, and the per-channel report.
import { SegmentedControl } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import type { ApiProblem } from "#lib/catalog/errors.js";
import { MarketplaceApi, marketplaceProblemText } from "#lib/marketplace/api.js";
import OrdersTab from "#lib/marketplace/orders-tab.svelte";
import ReportTab from "#lib/marketplace/report-tab.svelte";
import ShopsTab from "#lib/marketplace/shops-tab.svelte";
import PageHeader from "#lib/ui/page-header.svelte";

const m = messages.marketplace;
const api = new MarketplaceApi(makeApiClient(), () => session.businessId);

type Tab = "shops" | "orders" | "report";
let tab = $state<Tab>("shops");
let problem = $state<ApiProblem | null>(null);

const notActive = $derived(problem?.code === "module_not_active");
const forbidden = $derived(problem?.status === 403);
const options = [
  { value: "shops" as const, label: m.tabs.shops },
  { value: "orders" as const, label: m.tabs.orders },
  { value: "report" as const, label: m.tabs.report },
];

function onproblem(p: unknown) {
  problem = p as ApiProblem;
}
</script>

<svelte:head><title>{m.title}</title></svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={m.lead} />
  {#if notActive}
    <Alert data-testid="marketplace-not-active"><AlertDescription>{m.notActive} <a class="underline" href="/admin/modul">{m.toModules}</a></AlertDescription></Alert>
  {:else if forbidden}
    <Alert variant="destructive" role="alert"><AlertDescription>{m.forbidden}</AlertDescription></Alert>
  {:else if problem}
    <Alert variant="destructive" role="alert"><AlertDescription>{marketplaceProblemText(problem)}</AlertDescription></Alert>
  {:else}
    <div><SegmentedControl size="compact" label={m.tabs.label} {options} value={tab} onchange={(v: Tab) => (tab = v)} testid="marketplace-tabs" /></div>
    {#if tab === "shops"}<ShopsTab {api} {onproblem} />{:else if tab === "orders"}<OrdersTab {api} {onproblem} />{:else}<ReportTab {api} />{/if}
  {/if}
</main>

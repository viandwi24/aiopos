<script lang="ts">
// Tipe pelanggan dan harga (PAR-07): three tabs (Tipe, Harga, Pelanggan). Nothing has to be filled in for the module to
// stay quiet: without types the cashier is as without the module.
import { SegmentedControl } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import type { ApiProblem } from "#lib/catalog/errors.js";
import { PriceTypesApi, priceTypesProblemText } from "#lib/pricetypes/api.js";
import CustomersTab from "#lib/pricetypes/customers-tab.svelte";
import PricesTab from "#lib/pricetypes/prices-tab.svelte";
import TypesTab from "#lib/pricetypes/types-tab.svelte";
import PageHeader from "#lib/ui/page-header.svelte";

const m = messages.pricetypes;
const api = new PriceTypesApi(makeApiClient(), () => session.businessId);

type Tab = "types" | "prices" | "customers";
let tab = $state<Tab>("types");
let problem = $state<ApiProblem | null>(null);

const canManage = $derived(session.can("catalog.manage"));
const notActive = $derived(problem?.code === "module_not_active");
const forbidden = $derived(problem?.status === 403);
const options = [
  { value: "types" as const, label: m.tabs.types },
  { value: "prices" as const, label: m.tabs.prices },
  { value: "customers" as const, label: m.tabs.customers },
];

function onproblem(p: unknown) {
  problem = p as ApiProblem;
}
</script>

<svelte:head><title>{m.title}</title></svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={m.lead} />
  {#if notActive}
    <Alert data-testid="pricetypes-not-active"><AlertDescription>{m.notActive} <a class="underline" href="/admin/modul">{m.toModules}</a></AlertDescription></Alert>
  {:else if forbidden}
    <Alert variant="destructive" role="alert"><AlertDescription>{m.forbidden}</AlertDescription></Alert>
  {:else if problem}
    <Alert variant="destructive" role="alert"><AlertDescription>{priceTypesProblemText(problem)}</AlertDescription></Alert>
  {:else}
    <div><SegmentedControl size="compact" label={m.tabs.label} {options} value={tab} onchange={(v: Tab) => (tab = v)} testid="pricetypes-tabs" /></div>
    {#if tab === "types"}<TypesTab {api} {canManage} {onproblem} />
    {:else if tab === "prices"}<PricesTab {api} {canManage} {onproblem} />
    {:else}<CustomersTab {api} {canManage} {onproblem} />{/if}
  {/if}
</main>

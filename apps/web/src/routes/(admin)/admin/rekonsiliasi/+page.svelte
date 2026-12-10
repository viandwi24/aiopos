<script lang="ts">
// Reconciliation of QRIS payments with the provider's settlement (PKG-03): the match, the settlement report,
// importing a settlement and the provider routes. Reading needs report.view with every outlet in scope;
// importing, notes and routes need settings.manage (the server checks all of it).
import { Button } from "@pos/ui/ui/button";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import type { ProviderInfo } from "#lib/payments/reconcile-api.js";
import { ReconcileApi } from "#lib/payments/reconcile-api.js";
import ReconcileImport from "#lib/payments/reconcile-import.svelte";
import ReconcileMatch from "#lib/payments/reconcile-match.svelte";
import ReconcileReport from "#lib/payments/reconcile-report.svelte";
import ReconcileRoutes from "#lib/payments/reconcile-routes.svelte";
import { businessStore } from "#lib/shell/instance.js";
import PageHeader from "#lib/ui/page-header.svelte";

const m = messages.reconcile;
const api = new ReconcileApi(makeApiClient(), () => session.businessId);

type Tab = "match" | "report" | "import" | "routes";
let tab = $state<Tab>("match");
let providers = $state<ProviderInfo[]>([]);
let loadedFor = $state<string | null>(null);

const tz = $derived(businessStore.timezone);
const canManage = $derived(session.can("settings.manage"));
const tabs = $derived<Tab[]>(canManage ? ["match", "report", "import", "routes"] : ["match", "report"]);

// The provider list also feeds the filters. It is readable with settings.manage only: without it the filter
// lists just "all".
$effect(() => {
  if (!businessStore.ready || !session.businessId || loadedFor === session.businessId || !canManage) return;
  loadedFor = session.businessId;
  void api.routes().then((r) => {
    if (r.ok) providers = r.data.providers;
  });
});
</script>

<svelte:head>
  <title>{m.title}</title>
</svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={m.lead} />

  <div class="flex flex-wrap gap-2" role="tablist" aria-label={m.title}>
    {#each tabs as t (t)}
      <Button size="sm" role="tab" aria-selected={tab === t} variant={tab === t ? "default" : "outline"}
        onclick={() => (tab = t)} data-testid={`tab-${t}`}>{m.tabs[t]}</Button>
    {/each}
  </div>

  {#if businessStore.ready && session.businessId}
    {#if tab === "match"}
      <ReconcileMatch {api} {providers} {tz} canNote={canManage} />
    {:else if tab === "report"}
      <ReconcileReport {api} {providers} />
    {:else if tab === "import"}
      <ReconcileImport {api} {providers} {tz} />
    {:else}
      <ReconcileRoutes {api} />
    {/if}
  {/if}
</main>

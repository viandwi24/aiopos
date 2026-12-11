<script lang="ts">
// Where QRIS goes (PKG-03 routes, seen from CORE-38): Piti bawaan, Piti milik sendiri or another provider. A provider
// that has no active account for this business is listed, disabled, with the reason, so the owner sees what is missing.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import Panel from "../ui/panel.svelte";
import Select from "../ui/select.svelte";
import type { PaymentRoute, PitiApi, ProviderInfo } from "./api.js";
import { pitiProblemText } from "./errors.js";
import { notReadyProviders, primaryNotReady, providerName, qrisOptions } from "./rules.js";

let { api, version }: { api: PitiApi; version: number } = $props();

const m = messages.piti.route;
let providers = $state<ProviderInfo[]>([]);
let route = $state<PaymentRoute | null>(null);
let defaultProvider = $state<string | null>(null);
let loaded = $state(false);
let loadError = $state<string | null>(null);
let primary = $state("");
let busy = $state(false);
let saved = $state(false);
let error = $state<string | null>(null);

async function load() {
  loadError = null;
  const r = await api.routes();
  loaded = true;
  if (!r.ok) {
    loadError = pitiProblemText(r.problem);
    return;
  }
  providers = r.data.providers;
  defaultProvider = r.data.default_provider ?? null;
  route = r.data.routes.find((x) => x.method_code === "qris") ?? null;
  primary = route?.primary ?? "";
}

// A status refresh upstream can make a provider ready: read the routes again.
$effect(() => {
  void version;
  void load();
});

const options = $derived(qrisOptions(providers, route?.primary ?? null));
const missing = $derived(notReadyProviders(providers));
const brokenRoute = $derived(primaryNotReady(providers, route?.primary ?? null));
const chosen = $derived(options.find((o) => o.code === primary) ?? null);

async function save() {
  if (!route || busy) return;
  busy = true;
  saved = false;
  error = null;
  const r = await api.setRoute(route.method_code, primary, route.fallback ?? null, route.fallback_on);
  busy = false;
  if (!r.ok) {
    error = pitiProblemText(r.problem);
    return;
  }
  route = r.data;
  primary = r.data.primary ?? "";
  saved = true;
}
</script>

<Panel title={m.title} description={m.lead} testid="piti-route">
  {#if !loaded}
    <p class="text-[13px] text-muted-foreground" role="status">{messages.piti.loading}</p>
  {:else if loadError}
    <Alert variant="destructive" role="alert">
      <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
        {loadError}<Button size="sm" variant="outline" onclick={() => void load()}>{messages.common.retry}</Button>
      </AlertDescription>
    </Alert>
  {:else if !route}
    <p class="text-[13px] text-muted-foreground">{m.noQris}</p>
  {:else}
    <div class="grid gap-3 sm:max-w-md">
      <Select label={m.primary} bind:value={primary} data-testid="route-primary">
        <option value="">{defaultProvider ? fill(m.serverDefault, { code: defaultProvider }) : messages.reconcile.routes.none}</option>
        {#each options as o (o.code)}<option value={o.code} disabled={o.disabled}>{o.label}</option>{/each}
      </Select>
      {#each options.filter((o) => o.reason) as o (o.code)}
        <p class="text-xs text-muted-foreground" data-testid="route-reason">{providerName(o.code)}: {o.reason}</p>
      {/each}
      {#if brokenRoute}
        <Alert variant="destructive" role="alert" data-testid="route-broken"><AlertDescription>{fill(m.brokenRoute, { code: providerName(route.primary ?? "") })}</AlertDescription></Alert>
      {/if}
      {#if missing.length > 0}<p class="text-xs text-muted-foreground" data-testid="route-removed-note">{m.removedKeys}</p>{/if}
      {#if route.effective}<p class="text-xs text-muted-foreground" data-testid="route-effective">{fill(m.serving, { code: providerName(route.effective) })}</p>{/if}
      {#if error}<Alert variant="destructive" role="alert"><AlertDescription>{error}</AlertDescription></Alert>{/if}
      <div class="flex flex-wrap items-center gap-2">
        <Button disabled={busy || chosen?.disabled} onclick={() => void save()} data-testid="route-save">{busy ? m.saving : m.save}</Button>
        {#if saved}<span class="text-[13px] text-foreground-2" role="status">{m.saved}</span>{/if}
      </div>
      <p class="text-xs text-muted-foreground">{m.cashierNote} <a href="/admin/rekonsiliasi" class="font-medium text-primary-strong hover:text-primary-hover">{messages.shell.nav.reconcile}</a></p>
    </div>
  {/if}
</Panel>

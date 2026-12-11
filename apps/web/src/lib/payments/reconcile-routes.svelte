<script lang="ts">
// Which provider serves each QRIS method, and the optional fallback (PKG-03, settings.manage). The cashier still
// sees one QRIS button. The rules that prevent a double charge are in docs/architecture/payments.md section 6.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { onMount } from "svelte";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import { qrisOptions } from "../piti/rules.js";
import type { FallbackOn, PaymentRoute, ReconcileApi, RoutesView } from "./reconcile-api.js";
import { problemTextOf, routeError } from "./reconcile-rules.js";

let { api }: { api: ReconcileApi } = $props();

const m = messages.reconcile.routes;
let view = $state<RoutesView | null>(null);
let error = $state<string | null>(null);
let draft = $state<Record<string, { primary: string; fallback: string; on: FallbackOn }>>({});
let busy = $state<Record<string, boolean>>({});
let rowError = $state<Record<string, string>>({});
let saved = $state<Record<string, boolean>>({});

onMount(() => void load());

function seed(r: PaymentRoute) {
  draft[r.method_code] = { primary: r.primary ?? "", fallback: r.fallback ?? "", on: r.fallback_on };
}

async function load() {
  error = null;
  const r = await api.routes();
  if (!r.ok) {
    error = problemTextOf(r.problem);
    return;
  }
  view = r.data;
  for (const route of r.data.routes) seed(route);
}

async function save(route: PaymentRoute) {
  const d = draft[route.method_code];
  if (!d) return;
  const bad = routeError(d.primary, d.fallback);
  if (bad) {
    rowError = { ...rowError, [route.method_code]: bad };
    return;
  }
  busy = { ...busy, [route.method_code]: true };
  rowError = { ...rowError, [route.method_code]: "" };
  saved = { ...saved, [route.method_code]: false };
  const r = await api.setRoute(route.method_code, d.primary, d.fallback, d.on);
  busy = { ...busy, [route.method_code]: false };
  if (!r.ok) {
    rowError = { ...rowError, [route.method_code]: problemTextOf(r.problem) };
    return;
  }
  if (view)
    view = { ...view, routes: view.routes.map((x) => (x.method_code === route.method_code ? r.data : x)) };
  seed(r.data);
  saved = { ...saved, [route.method_code]: true };
}

const selectClass =
  "h-9 w-full rounded-md border border-input bg-card px-2.5 text-sm outline-none focus-visible:border-ring focus-visible:shadow-ring";
</script>

<section class="grid gap-3">
  <p class="text-[13px] text-foreground-2">{m.lead}</p>
  {#if error}
    <Alert variant="destructive" role="alert">
      <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
        {error}
        <Button size="sm" variant="outline" onclick={load}>{messages.common.retry}</Button>
      </AlertDescription>
    </Alert>
  {:else if !view}
    <div class="grid gap-2" role="status" aria-label={messages.reconcile.loading}><Skeleton class="h-28 w-full" /></div>
  {:else}
    {#if view.routes.length === 0}
      <p class="text-[13px] text-muted-foreground">{m.noMethods}</p>
    {/if}
    {#each view.routes as route (route.method_code)}
      {@const d = draft[route.method_code]}
      {#if d}
        <div class="grid gap-3 rounded-xl border border-border bg-card p-3" data-testid="route-row">
          <div class="flex flex-wrap items-center gap-2">
            <h2 class="text-[14px] font-medium">{route.method_name}</h2>
            {#if route.effective}<span class="text-xs text-muted-foreground">{fill(m.effective, { code: route.effective })}</span>{/if}
            {#if !route.method_enabled}<span class="text-xs text-muted-foreground">{m.disabledMethod}</span>{/if}
          </div>
          <div class="grid gap-3 sm:grid-cols-2">
            <label class="grid gap-1 text-[13px] font-medium">
              {m.primary}
              <select class={selectClass} bind:value={d.primary} data-testid="route-primary">
                <option value="">{view.default_provider ? fill(m.default, { code: view.default_provider }) : m.none}</option>
                {#each qrisOptions(view.providers, route.primary ?? null) as p (p.code)}<option value={p.code} disabled={p.disabled}>{p.label}</option>{/each}
              </select>
            </label>
            <label class="grid gap-1 text-[13px] font-medium">
              {m.fallback}
              <select class={selectClass} bind:value={d.fallback} disabled={d.primary === ""} data-testid="route-fallback">
                <option value="">{m.none}</option>
                {#each qrisOptions(view.providers, route.fallback ?? null).filter((p) => p.code !== d.primary) as p (p.code)}<option value={p.code} disabled={p.disabled}>{p.label}</option>{/each}
              </select>
            </label>
          </div>
          {#each qrisOptions(view.providers, null).filter((p) => p.reason) as p (p.code)}
            <p class="text-xs text-muted-foreground" data-testid="route-reason">{p.label}: {p.reason}</p>
          {/each}
          {#if d.fallback !== ""}
            <label class="grid gap-1 text-[13px] font-medium">
              {m.fallbackOn}
              <select class={selectClass} bind:value={d.on} data-testid="route-fallback-on">
                <option value="failure">{m.onFailure}</option>
                <option value="failure_or_timeout">{m.onTimeout}</option>
              </select>
            </label>
            <p class="text-xs text-muted-foreground"><span class="font-medium">{m.riskTitle}.</span> {m.risk}</p>
          {/if}
          <div class="flex flex-wrap items-center gap-2">
            <Button size="sm" disabled={busy[route.method_code]} onclick={() => save(route)} data-testid="route-save">
              {busy[route.method_code] ? m.saving : m.save}
            </Button>
            {#if saved[route.method_code]}<span class="text-[13px] text-foreground-2" role="status">{m.saved}</span>{/if}
            {#if rowError[route.method_code]}<p class="text-[13px] text-destructive-text" role="alert">{rowError[route.method_code]}</p>{/if}
          </div>
        </div>
      {/if}
    {/each}
  {/if}
</section>

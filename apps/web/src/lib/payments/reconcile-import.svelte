<script lang="ts">
// Import of a provider's settlement (PKG-03): a CSV file, or a pull through the adapter's API. Importing the same
// data twice adds nothing; lines already stored with other numbers are reported, never overwritten.
import { formatIDR } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { Input } from "@pos/ui/ui/input";
import { onMount } from "svelte";
import { messages } from "#lib";
import { todayIn } from "../accounting/api.js";
import { fill } from "../catalog/text.js";
import { dateTimeIn } from "../time.js";
import type { Batch, ImportResult, ProviderInfo, ReconcileApi } from "./reconcile-api.js";
import { MAX_CSV_BYTES, problemTextOf, pullProviders, qrisProviders } from "./reconcile-rules.js";

let { api, providers, tz }: { api: ReconcileApi; providers: ProviderInfo[]; tz: string } = $props();

const m = messages.reconcile.import;
const fileProviders = $derived(qrisProviders(providers));
const pullable = $derived(pullProviders(providers));
let fileProvider = $state("");
let pullProvider = $state("");
let from = $state("");
let to = $state("");
let file = $state<File | null>(null);
let busy = $state(false);
let error = $state<string | null>(null);
let result = $state<ImportResult | null>(null);
let batches = $state<Batch[]>([]);

$effect(() => {
  if (fileProvider === "" && fileProviders[0]) fileProvider = fileProviders[0].code;
  if (pullProvider === "" && pullable[0]) pullProvider = pullable[0].code;
  if (from === "" && to === "") {
    from = todayIn(tz, new Date(Date.now() - 6 * 86_400_000));
    to = todayIn(tz);
  }
});

onMount(() => void loadBatches());

async function loadBatches() {
  const r = await api.batches();
  if (r.ok) batches = r.data.items;
}

async function done(r: Awaited<ReturnType<ReconcileApi["importCsv"]>>) {
  busy = false;
  if (!r.ok) {
    error = problemTextOf(r.problem);
    return;
  }
  result = r.data;
  void loadBatches();
}

async function upload() {
  error = null;
  result = null;
  if (!file) {
    error = m.noFile;
    return;
  }
  if (file.size > MAX_CSV_BYTES) {
    error = m.fileTooBig;
    return;
  }
  busy = true;
  await done(await api.importCsv(fileProvider, await file.text()));
}

async function pull() {
  error = null;
  result = null;
  busy = true;
  await done(await api.pull(pullProvider, from, to));
}

const selectClass =
  "h-9 rounded-md border border-input bg-card px-2.5 text-sm outline-none focus-visible:border-ring focus-visible:shadow-ring";
</script>

<section class="grid gap-3">
  <div class="grid gap-3 rounded-xl border border-border bg-card p-3">
    <h2 class="text-[14px] font-medium">{m.fileTitle}</h2>
    <p class="text-[13px] text-foreground-2">{m.fileHelp}</p>
    <div class="flex flex-wrap items-end gap-3">
      <label class="grid gap-1 text-[13px] font-medium">
        {m.provider}
        <select class={selectClass} bind:value={fileProvider}>
          {#each fileProviders as p (p.code)}<option value={p.code}>{p.code}</option>{/each}
        </select>
      </label>
      <label class="grid gap-1 text-[13px] font-medium">
        {m.chooseFile}
        <input type="file" accept=".csv,text/csv" class="text-[13px]" data-testid="import-file"
          onchange={(e) => (file = (e.currentTarget as HTMLInputElement).files?.[0] ?? null)} />
      </label>
      <Button size="sm" disabled={busy} onclick={upload} data-testid="import-run">{busy ? m.running : m.run}</Button>
    </div>
  </div>

  <div class="grid gap-3 rounded-xl border border-border bg-card p-3">
    <h2 class="text-[14px] font-medium">{m.pullTitle}</h2>
    {#if pullable.length === 0}
      <p class="text-[13px] text-muted-foreground">{m.noPull}</p>
    {:else}
      <p class="text-[13px] text-foreground-2">{m.pullHelp}</p>
      <div class="flex flex-wrap items-end gap-3">
        <label class="grid gap-1 text-[13px] font-medium">
          {m.provider}
          <select class={selectClass} bind:value={pullProvider}>
            {#each pullable as p (p.code)}<option value={p.code}>{p.code}</option>{/each}
          </select>
        </label>
        <label class="grid gap-1 text-[13px] font-medium">{messages.reconcile.filters.from}<Input type="date" bind:value={from} /></label>
        <label class="grid gap-1 text-[13px] font-medium">{messages.reconcile.filters.to}<Input type="date" bind:value={to} /></label>
        <Button size="sm" variant="outline" disabled={busy} onclick={pull} data-testid="pull-run">{busy ? m.running : m.pullRun}</Button>
      </div>
    {/if}
  </div>

  {#if error}
    <Alert variant="destructive" role="alert"><AlertDescription>{error}</AlertDescription></Alert>
  {/if}
  {#if result}
    <div class="grid gap-1 rounded-xl border border-border bg-card p-3 text-[13px]" role="status" data-testid="import-result">
      <p>{result.inserted === 0 ? m.nothingNew : fill(m.result, { inserted: String(result.inserted), duplicates: String(result.duplicates) })}</p>
      {#if result.inserted === 0 && result.duplicates > 0}<p class="text-muted-foreground">{fill(m.result, { inserted: "0", duplicates: String(result.duplicates) })}</p>{/if}
      {#if result.conflicts.length > 0}
        <p class="text-destructive-text">{fill(m.conflicts, { count: String(result.conflicts.length), refs: result.conflicts.slice(0, 5).join(", ") })}</p>
      {/if}
    </div>
  {/if}

  <section class="grid gap-1.5 rounded-xl border border-border bg-card p-3" aria-label={m.batchesTitle}>
    <h2 class="text-[14px] font-medium">{m.batchesTitle}</h2>
    {#if batches.length === 0}
      <p class="text-[13px] text-muted-foreground">{m.batchesEmpty}</p>
    {:else}
      <ul class="grid gap-1 text-[13px]">
        {#each batches as b (b.id)}
          <li class="num">
            <span class="font-medium">{b.provider_code}</span> · {m.source[b.source] ?? b.source} · {dateTimeIn(b.imported_at, tz)}
            <span class="text-muted-foreground"> · {fill(m.batchLine, { count: String(b.line_count), gross: formatIDR(b.gross_total), fee: formatIDR(b.fee_total), net: formatIDR(b.net_total) })}</span>
          </li>
        {/each}
      </ul>
    {/if}
  </section>
</section>

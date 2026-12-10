<script lang="ts">
// Reports (CORE-31, A-09): one frame for the five standard reports. The filter (date preset or chosen days in the
// business zone, outlet) is shared by every tab and kept in the URL; the export buttons download the report shown
// as .xlsx or .csv through the API with the session cookie (US-132).
import { cn } from "@pos/ui";
import { Button } from "@pos/ui/ui/button";
import DownloadSimpleIcon from "phosphor-svelte/lib/DownloadSimple";
import type { Snippet } from "svelte";
import { messages } from "#lib";
import { fill } from "#lib/catalog/text.js";
import { dayIn } from "#lib/home/summary.js";
import {
  type ExportFormat,
  exportName,
  filterFromUrl,
  filterToUrl,
  PRESETS,
  type Preset,
  withPreset,
} from "#lib/reports/filters.js";
import { rangeText } from "#lib/reports/format.js";
import { reportFilter, reportProblemText, reportsApi, visitorView } from "#lib/reports/state.svelte.js";
import { tabAt, visibleTabs } from "#lib/reports/tabs.js";
import { businessStore } from "#lib/shell/instance.js";
import PageHeader from "#lib/ui/page-header.svelte";
import { replaceState } from "$app/navigation";
import { page } from "$app/state";

let { children }: { children: Snippet } = $props();

const m = messages.reports;
const f = m.filter;
const tz = $derived(businessStore.timezone);
const today = $derived(dayIn(tz));
const outlets = $derived(businessStore.outlets);
const tab = $derived(tabAt(page.url.pathname));
const tabs = $derived(visibleTabs(outlets.length));
const filter = $derived(reportFilter.filter);

let exporting = $state<ExportFormat | null>(null);
let exportError = $state<string | null>(null);

// The filter is read from the URL once the business zone is known, since "today" depends on it.
$effect(() => {
  if (!businessStore.ready || reportFilter.filter !== null) return;
  reportFilter.filter = filterFromUrl(page.url.searchParams, today);
});

// Another business: start again from the URL's filter in its zone.
$effect(() => {
  if (!businessStore.ready) reportFilter.filter = null;
});

$effect(() => {
  if (!filter) return;
  const url = `${page.url.pathname}${filterToUrl(filter)}`;
  if (`${page.url.pathname}${page.url.search}` !== url) void replaceState(url, {});
});

function choose(preset: Preset) {
  if (!reportFilter.filter) return;
  reportFilter.filter = withPreset(reportFilter.filter, preset, today);
}

async function download(format: ExportFormat) {
  const query = reportFilter.query;
  if (!query || exporting) return;
  exporting = format;
  exportError = null;
  const answer = await reportsApi.export(tab.report, query, format, visitorView.group);
  exporting = null;
  if (!answer.ok) {
    exportError = fill(m.export.failed, { reason: reportProblemText(answer.problem) });
    return;
  }
  const url = URL.createObjectURL(answer.data.blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = answer.data.filename ?? exportName(tab.report, query, format);
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

const control =
  "h-9 rounded-md border border-input bg-card px-2.5 text-sm outline-none focus-visible:border-ring focus-visible:shadow-ring";
</script>

<svelte:head>
  <title>{tab.label} · {m.title}</title>
</svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={m.lead}>
    {#snippet actions()}
      {#each tab.exportable ? (["xlsx", "csv"] as const) : [] as format (format)}
        <Button
          size="sm"
          variant="outline"
          disabled={reportFilter.query === null || exporting !== null}
          onclick={() => download(format)}
          data-testid={`export-${format}`}
        >
          <DownloadSimpleIcon class="size-4" aria-hidden="true" />
          {exporting === format ? m.export.working : m.export[format]}
        </Button>
      {/each}
    {/snippet}
  </PageHeader>

  {#if exportError}<p class="text-[13px] text-destructive-text" role="alert">{exportError}</p>{/if}

  <nav aria-label={m.tabsLabel} class="-mx-1 overflow-x-auto">
    <ul class="flex min-w-max gap-1 border-b border-border px-1">
      {#each tabs as item (item.id)}
        <li>
          <a
            href={`${item.href}${filter ? filterToUrl(filter) : ""}`}
            class={cn(
              "-mb-px inline-flex h-9 items-center border-b-2 px-3 text-[14px] whitespace-nowrap",
              item.id === tab.id
                ? "border-primary font-medium text-foreground"
                : "border-transparent text-muted-foreground hover:text-foreground",
            )}
            aria-current={item.id === tab.id ? "page" : undefined}
          >
            {item.label}
          </a>
        </li>
      {/each}
    </ul>
  </nav>

  {#if filter}
    <section aria-label={f.label} class="grid gap-3 rounded-xl border border-border bg-card p-3">
      <div class="flex flex-wrap items-end gap-3">
        <div class="grid gap-1">
          <span class="text-[13px] font-medium" id="report-range">{f.range}</span>
          <div class="flex flex-wrap gap-1 rounded-lg bg-secondary p-1" role="group" aria-labelledby="report-range">
            {#each PRESETS as preset (preset)}
              <button
                type="button"
                class={cn(
                  "h-8 rounded-md px-3 text-[13px] whitespace-nowrap",
                  filter.preset === preset ? "bg-card font-medium text-foreground shadow-sm" : "text-muted-foreground hover:text-foreground",
                )}
                aria-pressed={filter.preset === preset}
                onclick={() => choose(preset)}
                data-testid={`preset-${preset}`}
              >
                {f.presets[preset]}
              </button>
            {/each}
          </div>
        </div>
        {#if filter.preset === "custom" && reportFilter.filter}
          <label class="grid gap-1 text-[13px] font-medium">
            {f.from}
            <input type="date" class={cn(control, "font-mono")} max={filter.to || undefined} bind:value={reportFilter.filter.from} data-testid="filter-from" />
          </label>
          <label class="grid gap-1 text-[13px] font-medium">
            {f.to}
            <input type="date" class={cn(control, "font-mono")} min={filter.from || undefined} bind:value={reportFilter.filter.to} data-testid="filter-to" />
          </label>
        {/if}
        {#if outlets.length > 1 && reportFilter.filter}
          <label class="grid gap-1 text-[13px] font-medium">
            {f.outlet}
            <select class={control} bind:value={reportFilter.filter.outlet} data-testid="filter-outlet">
              <option value="">{f.allOutlets}</option>
              {#each outlets as outlet (outlet.id)}<option value={outlet.id}>{outlet.name}</option>{/each}
            </select>
          </label>
        {/if}
      </div>
      {#if reportFilter.error}
        <p class="text-[13px] text-destructive-text" role="alert">{reportFilter.error}</p>
      {:else if reportFilter.query}
        <p class="num text-[13px] text-muted-foreground">
          {fill(f.showing, { range: rangeText(reportFilter.query.from, reportFilter.query.to), tz })}
        </p>
      {/if}
    </section>
  {/if}

  {@render children()}
</main>

<script lang="ts">
// The match of POS QRIS payments with the provider's settlement (PKG-03). A difference never changes a payment:
// the owner writes a note (settings.manage), kept as a new row.
import { formatIDR } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Input } from "@pos/ui/ui/input";
import { Skeleton } from "@pos/ui/ui/skeleton";
import CheckCircleIcon from "phosphor-svelte/lib/CheckCircle";
import { untrack } from "svelte";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import { dateTimeIn } from "../time.js";
import EmptyState from "../ui/empty-state.svelte";
import type { ProviderInfo, ReconcileApi, ReconFilter, ReconPage, ReconRow } from "./reconcile-api.js";
import ReconcileExport from "./reconcile-export.svelte";
import ReconcileFilters from "./reconcile-filters.svelte";
import {
  differenceOf,
  needsAttention,
  noteError,
  PAGE_SIZE,
  pageWindow,
  problemTextOf,
  statusText,
  statusVariant,
} from "./reconcile-rules.js";

let {
  api,
  providers,
  tz,
  canNote,
}: { api: ReconcileApi; providers: ProviderInfo[]; tz: string; canNote: boolean } = $props();

const m = messages.reconcile;
let filter = $state<ReconFilter>({ provider: "", status: "", from: "", to: "" });
let offset = $state(0);
let page = $state<ReconPage | null>(null);
let loading = $state(true);
let error = $state<string | null>(null);
let open = $state<string | null>(null);
let notes = $state<Record<string, string>>({});
let busy = $state<Record<string, boolean>>({});
let rowError = $state<Record<string, string>>({});
let saved = $state<string | null>(null);

const key = (r: ReconRow) => `${r.provider_code}/${r.provider_ref}`;

// A new filter starts again from the first page; a slow answer to an older read never replaces a newer one.
let run = 0;
$effect(() => {
  const current = { ...filter };
  const at = offset;
  untrack(() => void load(current, at));
});
$effect(() => {
  void [filter.provider, filter.status, filter.from, filter.to];
  untrack(() => {
    offset = 0;
  });
});

async function load(f: ReconFilter, at: number) {
  const mine = ++run;
  loading = true;
  error = null;
  const r = await api.reconciliation(f, at, PAGE_SIZE);
  if (mine !== run) return;
  loading = false;
  if (!r.ok) {
    page = null;
    error = problemTextOf(r.problem);
    return;
  }
  page = r.data;
}

async function saveNote(row: ReconRow) {
  const k = key(row);
  const bad = noteError(notes[k] ?? "");
  if (bad) {
    rowError = { ...rowError, [k]: bad };
    return;
  }
  busy = { ...busy, [k]: true };
  rowError = { ...rowError, [k]: "" };
  const r = await api.addNote(row, notes[k] ?? "");
  busy = { ...busy, [k]: false };
  if (!r.ok) {
    rowError = { ...rowError, [k]: problemTextOf(r.problem) };
    return;
  }
  notes = { ...notes, [k]: "" };
  open = null;
  saved = m.match.noteSaved;
  void load({ ...filter }, offset);
}

const win = $derived(pageWindow(offset, page?.items.length ?? 0, page?.total ?? 0));
</script>

<section class="grid gap-3">
  <div class="flex flex-wrap items-end justify-between gap-3 rounded-xl border border-border bg-card p-3">
    <ReconcileFilters bind:filter {providers} />
    <ReconcileExport {api} report="reconciliation" {filter} disabled={loading || error !== null} />
  </div>

  {#if page && page.summary.length > 0}
    <ul class="flex flex-wrap gap-2" aria-label={m.tabs.match}>
      {#each page.summary as s (s.status)}
        <li>
          <Badge variant={statusVariant(s.status)} shape="pill" title={m.statusHelp[s.status] ?? ""}>
            {statusText(s.status)}: {s.count} · {formatIDR(s.amount)}
          </Badge>
        </li>
      {/each}
    </ul>
  {/if}

  {#if saved}<p class="text-[13px] text-foreground-2" role="status">{saved}</p>{/if}

  {#if error}
    <Alert variant="destructive" role="alert">
      <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
        {error}
        <Button size="sm" variant="outline" onclick={() => load({ ...filter }, offset)}>{messages.common.retry}</Button>
      </AlertDescription>
    </Alert>
  {:else if loading && !page}
    <div class="grid gap-2" role="status" aria-label={m.loading}>
      {#each [0, 1, 2] as n (n)}<Skeleton class="h-14 w-full" />{/each}
    </div>
  {:else if page && page.items.length === 0}
    <EmptyState icon={CheckCircleIcon} title={m.match.empty} />
  {:else if page}
    <ul class="grid gap-2" aria-label={m.tabs.match}>
      {#each page.items as row (key(row))}
        {@const k = key(row)}
        {@const diff = differenceOf(row)}
        <li class="grid gap-2 rounded-xl border border-border bg-card p-3" data-testid="recon-row" data-status={row.status}>
          <div class="flex flex-wrap items-center gap-2">
            <Badge variant={statusVariant(row.status)} shape="pill" title={m.statusHelp[row.status] ?? ""}>{statusText(row.status)}</Badge>
            <span class="font-mono text-[13px]">{row.provider_ref}</span>
            <span class="text-xs text-muted-foreground">{row.provider_code} · {dateTimeIn(row.event_at, tz)}</span>
            {#if row.note_count > 0}<Badge variant="info" shape="pill">{fill(m.match.noteCount, { count: String(row.note_count) })}</Badge>{/if}
          </div>
          <dl class="num grid grid-cols-2 gap-x-4 gap-y-1 text-[13px] sm:grid-cols-5">
            <div><dt class="text-xs text-muted-foreground">{m.match.colPos}</dt><dd>{row.pos_amount == null ? "-" : formatIDR(row.pos_amount)}</dd></div>
            <div><dt class="text-xs text-muted-foreground">{m.match.colGross}</dt><dd>{row.provider_gross == null ? "-" : formatIDR(row.provider_gross)}</dd></div>
            <div><dt class="text-xs text-muted-foreground">{m.match.colFee}</dt><dd>{row.provider_fee == null ? "-" : formatIDR(row.provider_fee)}</dd></div>
            <div><dt class="text-xs text-muted-foreground">{m.match.colNet}</dt><dd>{row.provider_net == null ? "-" : formatIDR(row.provider_net)}</dd></div>
            <div><dt class="text-xs text-muted-foreground">{m.match.colDiff}</dt><dd class={diff ? "text-destructive-text" : ""}>{diff == null ? "-" : formatIDR(diff)}</dd></div>
          </dl>
          {#if row.last_note}<p class="text-[13px] text-foreground-2">{m.match.note}: {row.last_note}</p>{/if}
          {#if canNote && needsAttention(row.status)}
            {#if open === k}
              <div class="grid gap-2 border-t border-border pt-2 sm:grid-cols-[1fr_auto]">
                <Input
                  maxlength={200}
                  placeholder={m.match.notePlaceholder}
                  aria-label={m.match.note}
                  value={notes[k] ?? ""}
                  oninput={(e) => (notes = { ...notes, [k]: (e.currentTarget as HTMLInputElement).value })}
                />
                <Button size="sm" disabled={busy[k]} onclick={() => saveNote(row)} data-testid="recon-save-note">
                  {busy[k] ? m.match.saving : m.match.saveNote}
                </Button>
                {#if rowError[k]}<p class="text-[13px] text-destructive-text sm:col-span-2" role="alert">{rowError[k]}</p>{/if}
              </div>
            {:else}
              <div><Button size="sm" variant="outline" onclick={() => (open = k)} data-testid="recon-add-note">{m.match.addNote}</Button></div>
            {/if}
          {/if}
        </li>
      {/each}
    </ul>
    <div class="flex flex-wrap items-center justify-between gap-2 text-[13px] text-muted-foreground">
      <span class="num">{fill(m.match.paging, { from: String(win.from), to: String(win.to), total: String(page.total) })}</span>
      <div class="flex gap-2">
        <Button size="sm" variant="outline" disabled={offset === 0 || loading} onclick={() => (offset = Math.max(0, offset - PAGE_SIZE))}>{m.match.prev}</Button>
        <Button size="sm" variant="outline" disabled={win.to >= page.total || loading} onclick={() => (offset += PAGE_SIZE)}>{m.match.next}</Button>
      </div>
    </div>
  {/if}
</section>

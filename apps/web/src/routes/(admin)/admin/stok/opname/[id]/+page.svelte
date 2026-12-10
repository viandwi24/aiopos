<script lang="ts">
// One stock count (opname, CORE-29, flow F12). A draft has two steps: "Hitung", where the physical quantity of
// every tracked variant of the outlet is typed (blind: the system stock is not shown, so it cannot steer the
// count), and "Tinjau", where the server's differences against the stock at the start are listed before
// finishing. Typed counts are saved in batches (`PUT .../lines`) shortly after typing or on Enter, so a closed tab
// loses at most the last second. Closed counts show the review only.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Input } from "@pos/ui/ui/input";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import ArrowLeftIcon from "phosphor-svelte/lib/ArrowLeft";
import CheckIcon from "phosphor-svelte/lib/Check";
import WarningIcon from "phosphor-svelte/lib/Warning";
import { onMount, tick } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { refusalKept } from "#lib/api/result.js";
import { session } from "#lib/api/session.svelte.js";
import type { ApiProblem } from "#lib/catalog/errors.js";
import { fill } from "#lib/catalog/text.js";
import { uuidv7 } from "#lib/ids.js";
import { businessStore } from "#lib/shell/instance.js";
import { StockApi, type StockCount, type StockLevel } from "#lib/stock/api.js";
import {
  type CountRow,
  countRows,
  editState,
  filterRows,
  invalidEdits,
  pendingLines,
  progress,
  reviewLines,
  reviewSummary,
  settleEdits,
  shownText,
} from "#lib/stock/count.js";
import { itemName } from "#lib/stock/levels.js";
import { stockProblemText } from "#lib/stock/movements.js";
import { formatQty, fromApi } from "#lib/stock/qty.js";
import { dateTimeIn } from "#lib/time.js";
import ConfirmDialog from "#lib/ui/confirm-dialog.svelte";
import PageHeader from "#lib/ui/page-header.svelte";
import { beforeNavigate } from "$app/navigation";
import { page } from "$app/state";

const m = messages.stock;
const c = m.count;
const api = new StockApi(makeApiClient(), () => session.businessId);
/** Quiet time after typing before the typed counts are sent. */
const SAVE_AFTER_MS = 800;

let count = $state<StockCount | null>(null);
let levels = $state<StockLevel[]>([]);
let loadProblem = $state<ApiProblem | null>(null);
let loading = $state(true);
let step = $state<"count" | "review">("count");
let search = $state("");
let onlyUncounted = $state(false);
let onlyDiff = $state(true);
let edits = $state<Record<string, string>>({});
let saving = $state(false);
let saveError = $state<string | null>(null);
let unsynced = $state(0);
let finishOpen = $state(false);
let cancelOpen = $state(false);
let closing = $state(false);
let closeError = $state<string | null>(null);
let finishKey = uuidv7();
let saveTimer: ReturnType<typeof setTimeout> | null = null;
let saveAgain = false;
const inputs: Record<string, HTMLInputElement | undefined> = {};

const id = $derived(page.params.id ?? "");
const tz = $derived(businessStore.timezone);
const draft = $derived(count?.status === "draft");
const rows = $derived(count ? countRows(levels, count.lines) : []);
const visible = $derived(filterRows(rows, search, onlyUncounted, edits));
const pending = $derived(pendingLines(rows, edits));
const invalid = $derived(invalidEdits(rows, edits));
const done = $derived(progress(rows, edits));
const percent = $derived(done.total === 0 ? 0 : Math.round((done.done * 100) / done.total));
const summary = $derived(count ? reviewSummary(count.lines) : null);
const review = $derived(count ? reviewLines(count.lines, onlyDiff) : []);
const diffCount = $derived(summary ? summary.plus + summary.minus : 0);

onMount(() => {
  void load();
  const warn = (event: BeforeUnloadEvent) => {
    if (pending.length > 0 || saving) event.preventDefault();
  };
  window.addEventListener("beforeunload", warn);
  return () => window.removeEventListener("beforeunload", warn);
});

// Leaving inside the app: send what is typed first (it is a draft; nothing is lost by saving it).
beforeNavigate(() => {
  if (pending.length > 0) void flush();
});

async function load() {
  loading = true;
  loadProblem = null;
  const result = await api.count(id);
  if (!result.ok) {
    loading = false;
    loadProblem = result.problem;
    return;
  }
  count = result.data;
  step = result.data.status === "draft" ? "count" : "review";
  if (result.data.status === "draft") {
    const [all, devices] = await Promise.all([api.allLevels(result.data.outlet_id), api.devices()]);
    if (all.ok) levels = all.data.items.filter((l) => l.outlet_id === result.data.outlet_id);
    else loadProblem = all.problem;
    if (devices.ok)
      unsynced = (devices.data.items ?? []).filter(
        (d) => d.outlet_id === result.data.outlet_id && d.status === "active" && d.pending_mutations > 0,
      ).length;
  }
  loading = false;
}

function typed(row: CountRow, value: string) {
  edits = { ...edits, [row.variant_id]: value };
  saveError = null;
  if (saveTimer) clearTimeout(saveTimer);
  saveTimer = setTimeout(() => void flush(), SAVE_AFTER_MS);
}

/** Sends every changed, valid count in one call; edits typed while it runs go in the next one. */
async function flush(): Promise<boolean> {
  if (saveTimer) {
    clearTimeout(saveTimer);
    saveTimer = null;
  }
  if (count?.status !== "draft") return false;
  if (saving) {
    saveAgain = true;
    return false;
  }
  const lines = pendingLines(rows, edits);
  if (lines.length === 0) return true;
  saving = true;
  const result = await api.setLines(count.id, lines);
  saving = false;
  if (!result.ok) {
    saveError = fill(c.saveFailed, { reason: stockProblemText(result.problem) });
    if (result.problem.code === "count_closed") void load();
    return false;
  }
  count = result.data;
  edits = settleEdits(countRows(levels, result.data.lines), edits);
  if (saveAgain) {
    saveAgain = false;
    return flush();
  }
  return pendingLines(rows, edits).length === 0;
}

async function focusNext(row: CountRow, delta: 1 | -1) {
  const index = visible.findIndex((r) => r.variant_id === row.variant_id);
  const next = visible[index + delta];
  if (next) {
    inputs[next.variant_id]?.focus();
    inputs[next.variant_id]?.select();
  }
}

function onkeydown(event: KeyboardEvent, row: CountRow) {
  if (event.key === "Enter" || event.key === "ArrowDown") {
    event.preventDefault();
    if (event.key === "Enter") void flush();
    void focusNext(row, 1);
  } else if (event.key === "ArrowUp") {
    event.preventDefault();
    void focusNext(row, -1);
  }
}

async function toReview() {
  const ok = await flush();
  if (!ok && (pending.length > 0 || saveError)) return;
  step = "review";
  await tick();
  window.scrollTo({ top: 0 });
}

async function openFinish() {
  closeError = null;
  if (!(await flush()) && pending.length > 0) {
    saveError = c.pendingFirst;
    return;
  }
  finishOpen = true;
}

async function finish() {
  if (!count || closing) return;
  closing = true;
  closeError = null;
  const result = await api.finish(count.id, finishKey);
  closing = false;
  if (!result.ok) {
    closeError = stockProblemText(result.problem);
    if (refusalKept(result.problem)) finishKey = uuidv7();
    return;
  }
  count = result.data;
  finishOpen = false;
  step = "review";
  toast.success(c.finished);
}

async function cancel() {
  if (!count || closing) return;
  closing = true;
  closeError = null;
  const result = await api.cancel(count.id);
  closing = false;
  if (!result.ok) {
    closeError = stockProblemText(result.problem);
    return;
  }
  count = result.data;
  cancelOpen = false;
  edits = {};
  step = "review";
  toast.success(c.cancelled);
}

function diffClass(text: string): string {
  const v = fromApi(text) ?? 0;
  return v < 0 ? "text-destructive-text" : v > 0 ? "text-success-text" : "text-muted-foreground";
}

const statusTone = { draft: "warning", completed: "success", cancelled: "secondary" } as const;
</script>

<svelte:head>
  <title>{count ? fill(c.title, { outlet: count.outlet_name }) : m.counts.title}</title>
</svelte:head>

<main class="grid gap-[14px]">
  <a href="/admin/stok/opname" class="inline-flex w-fit items-center gap-1 text-[13px] text-muted-foreground hover:text-foreground">
    <ArrowLeftIcon class="size-3.5" aria-hidden="true" />{c.back}
  </a>

  {#if loading}
    <div class="grid gap-2" role="status" aria-label={m.counts.loading}>
      <Skeleton class="h-10 w-72" />
      {#each [0, 1, 2, 3, 4] as n (n)}<Skeleton class="h-11 w-full" />{/each}
    </div>
  {:else if !count}
    <Alert variant="destructive" role="alert">
      <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
        {loadProblem?.status === 404 ? c.notFound : loadProblem ? stockProblemText(loadProblem) : c.notFound}
        {#if loadProblem?.status !== 404}<Button size="sm" variant="outline" onclick={load}>{messages.common.retry}</Button>{/if}
      </AlertDescription>
    </Alert>
  {:else}
    <PageHeader
      title={fill(c.title, { outlet: count.outlet_name })}
      eyebrow={count.status === "draft"
        ? fill(c.meta, { time: dateTimeIn(count.started_at, tz), name: count.created_by_name })
        : fill(c.closedMeta, {
            status: m.counts.status[count.status],
            time: dateTimeIn(count.closed_at, tz),
            name: count.closed_by_name,
          })}
      lead={count.note || undefined}
    >
      {#snippet actions()}
        {#if count}
          <Badge variant={statusTone[count.status]}>{m.counts.status[count.status]}</Badge>
          {#if count.status === "completed"}
            <Button size="sm" variant="ghost" href={`/admin/stok/riwayat?reason=opname&outlet=${count.outlet_id}`}>{c.movements}</Button>
          {/if}
        {/if}
      {/snippet}
    </PageHeader>

    {#if draft}
      {#if unsynced > 0}
        <Alert variant="warning"><AlertDescription>{fill(c.unsyncedWarning, { count: unsynced })}</AlertDescription></Alert>
      {/if}

      <nav aria-label={c.steps.label} class="flex gap-2">
        <Button size="sm" variant={step === "count" ? "default" : "outline"} aria-current={step === "count" ? "step" : undefined} onclick={() => (step = "count")} data-testid="step-count">
          1 · {c.steps.count}
        </Button>
        <Button size="sm" variant={step === "review" ? "default" : "outline"} aria-current={step === "review" ? "step" : undefined} onclick={toReview} data-testid="step-review">
          2 · {c.steps.review}
        </Button>
      </nav>
    {/if}

    {#if loadProblem}
      <Alert variant="destructive" role="alert"><AlertDescription>{stockProblemText(loadProblem)}</AlertDescription></Alert>
    {/if}

    {#if draft && step === "count"}
      <section class="sticky top-0 z-10 grid gap-3 rounded-xl border border-border bg-card p-3" aria-label={c.steps.count}>
        <div class="flex flex-wrap items-center gap-3">
          <Input type="search" class="min-w-48 flex-1 bg-muted sm:max-w-xs" placeholder={c.search} aria-label={c.search} autocomplete="off" bind:value={search} data-testid="count-search" />
          <label class="inline-flex items-center gap-2 text-[13px]">
            <input type="checkbox" class="size-4 accent-[var(--primary)]" bind:checked={onlyUncounted} data-testid="count-only-uncounted" />
            {c.onlyUncounted}
          </label>
          <span class="ms-auto text-[13px]" aria-live="polite" data-testid="count-save-state">
            {#if saving}
              <span class="text-muted-foreground">{c.saving}</span>
            {:else if pending.length > 0}
              <span class="text-warning-text">{fill(c.unsaved, { count: pending.length })}</span>
            {:else if count.lines.length > 0}
              <span class="inline-flex items-center gap-1 text-success-text"><CheckIcon class="size-3.5" aria-hidden="true" />{c.saved}</span>
            {/if}
          </span>
        </div>
        <div class="grid gap-1">
          <div class="h-1.5 overflow-hidden rounded-full bg-secondary" role="progressbar" aria-valuemin={0} aria-valuemax={done.total} aria-valuenow={done.done} aria-label={fill(c.progress, done)}>
            <div class="h-full rounded-full bg-primary transition-[width]" style:width={`${percent}%`}></div>
          </div>
          <p class="text-xs text-muted-foreground" data-testid="count-progress">{fill(c.progress, done)}</p>
        </div>
      </section>

      {#if saveError}
        <Alert variant="destructive" role="alert">
          <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
            {saveError}
            <Button size="sm" variant="outline" onclick={() => flush()}>{c.retrySave}</Button>
          </AlertDescription>
        </Alert>
      {/if}

      <p class="text-[13px] text-muted-foreground">{c.blind} {c.keyboardHint}</p>

      {#if rows.length === 0}
        <p class="rounded-xl border border-dashed border-input bg-card px-6 py-10 text-center text-[14px] text-foreground-2">{c.noItems}</p>
      {:else if visible.length === 0}
        <p class="rounded-xl border border-dashed border-input bg-card px-6 py-10 text-center text-[14px] text-foreground-2">{c.noMatches}</p>
      {:else}
        <ul class="grid divide-y divide-border-2 rounded-xl border border-border bg-card">
          {#each visible as row (row.variant_id)}
            {@const st = editState(row, edits[row.variant_id])}
            <li class="flex items-center justify-between gap-3 px-3.5 py-2" data-testid="count-row">
              <label for={`count-${row.variant_id}`} class="grid min-w-0 gap-0.5">
                <span class="truncate text-[14px] font-medium">{row.name}</span>
                {#if row.sku}<span class="truncate font-mono text-xs text-muted-foreground">{row.sku}</span>{/if}
              </label>
              <span class="flex shrink-0 items-center gap-2">
                {#if invalid.has(row.variant_id)}
                  <span class="inline-flex items-center gap-1 text-xs text-destructive-text"><WarningIcon class="size-3.5" aria-hidden="true" />{c.invalid}</span>
                {:else if st === "changed"}
                  <span class="size-2 rounded-full bg-warning" aria-label={fill(c.unsaved, { count: 1 })}></span>
                {:else if row.saved !== null}
                  <CheckIcon class="size-3.5 text-success-text" aria-label={c.saved} />
                {/if}
                <input
                  id={`count-${row.variant_id}`}
                  bind:this={inputs[row.variant_id]}
                  class="h-9 w-28 rounded-md border border-input bg-card px-2.5 text-end font-mono text-sm tabular-nums outline-none placeholder:text-muted-foreground focus-visible:border-ring focus-visible:shadow-ring aria-invalid:border-destructive"
                  inputmode="decimal"
                  autocomplete="off"
                  enterkeyhint="next"
                  placeholder={c.notCounted}
                  aria-label={fill(c.countedOf, { name: row.name })}
                  aria-invalid={invalid.has(row.variant_id) ? true : undefined}
                  value={shownText(row, edits)}
                  oninput={(e) => typed(row, e.currentTarget.value)}
                  onkeydown={(e) => onkeydown(e, row)}
                  onblur={() => pending.length > 0 && flush()}
                  data-testid="count-input"
                />
              </span>
            </li>
          {/each}
        </ul>
      {/if}

      <div class="sticky bottom-0 flex flex-wrap justify-end gap-2 rounded-xl border border-border bg-card p-3">
        <Button variant="outline" onclick={() => ((closeError = null), (cancelOpen = true))} data-testid="count-cancel">{c.cancel}</Button>
        <Button onclick={toReview} disabled={invalid.size > 0} data-testid="count-to-review">{c.toReview}</Button>
      </div>
    {:else}
      <section class="grid gap-3" aria-label={c.steps.review}>
        {#if summary}
          <p class="text-[14px] text-foreground-2">{c.review.lead}</p>
          <p class="num text-[13px]" data-testid="count-summary">
            {fill(c.review.summary, { lines: summary.lines, plus: summary.plus, minus: summary.minus, same: summary.same })}
          </p>
        {/if}
        {#if count.lines.length === 0}
          <p class="rounded-xl border border-dashed border-input bg-card px-6 py-10 text-center text-[14px] text-foreground-2">{c.review.empty}</p>
        {:else}
          <label class="inline-flex items-center gap-2 text-[13px]">
            <input type="checkbox" class="size-4 accent-[var(--primary)]" bind:checked={onlyDiff} data-testid="review-only-diff" />
            {c.review.onlyDiff}
          </label>
          {#if review.length === 0}
            <p class="rounded-xl border border-dashed border-input bg-card px-6 py-8 text-center text-[14px] text-foreground-2">{c.review.noDiff}</p>
          {:else}
            <div class="hidden overflow-x-auto rounded-xl border border-border bg-card md:block">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{m.history.table.product}</TableHead>
                    <TableHead class="text-end">{c.review.system}</TableHead>
                    <TableHead class="text-end">{c.review.counted}</TableHead>
                    <TableHead class="text-end">{c.review.difference}</TableHead>
                    <TableHead>{c.review.by}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {#each review as line (line.variant_id)}
                    <TableRow data-testid="review-row">
                      <TableCell>
                        <span class="grid gap-0.5">
                          <span class="text-[13px] font-medium">{itemName(line)}</span>
                          {#if line.sku}<span class="font-mono text-xs text-muted-foreground">{line.sku}</span>{/if}
                        </span>
                      </TableCell>
                      <TableCell numeric>{formatQty(line.system_qty)}</TableCell>
                      <TableCell numeric>{formatQty(line.counted_qty)}</TableCell>
                      <TableCell numeric class="font-medium {diffClass(line.difference)}">{formatQty(line.difference, { sign: true })}</TableCell>
                      <TableCell class="text-[13px]">{line.counted_by_name || "–"}</TableCell>
                    </TableRow>
                  {/each}
                </TableBody>
              </Table>
            </div>
            <ul class="grid divide-y divide-border-2 rounded-xl border border-border bg-card md:hidden">
              {#each review as line (line.variant_id)}
                <li class="flex items-center justify-between gap-3 px-3.5 py-3">
                  <span class="grid min-w-0 gap-0.5">
                    <span class="truncate text-[14px] font-medium">{itemName(line)}</span>
                    <span class="num text-xs text-muted-foreground">{c.review.system} {formatQty(line.system_qty)} · {c.review.counted} {formatQty(line.counted_qty)}</span>
                  </span>
                  <span class="num text-[15px] font-medium {diffClass(line.difference)}">{formatQty(line.difference, { sign: true })}</span>
                </li>
              {/each}
            </ul>
          {/if}
        {/if}

        {#if draft}
          <div class="sticky bottom-0 flex flex-wrap justify-end gap-2 rounded-xl border border-border bg-card p-3">
            <Button variant="ghost" onclick={() => (step = "count")}>{c.toCount}</Button>
            <Button variant="outline" onclick={() => ((closeError = null), (cancelOpen = true))}>{c.cancel}</Button>
            <Button onclick={openFinish} disabled={count.lines.length === 0} data-testid="count-finish">{c.finish}</Button>
          </div>
        {/if}
      </section>
    {/if}
  {/if}
</main>

<ConfirmDialog
  bind:open={finishOpen}
  title={c.finishTitle}
  description={diffCount === 0 ? c.finishNoDiff : fill(c.finishDescription, { diff: diffCount })}
  confirmLabel={c.finishConfirm}
  busy={closing}
  error={closeError}
  onconfirm={finish}
/>

<ConfirmDialog
  bind:open={cancelOpen}
  title={c.cancelTitle}
  description={c.cancelDescription}
  confirmLabel={c.cancelConfirm}
  destructive
  busy={closing}
  error={closeError}
  onconfirm={cancel}
/>

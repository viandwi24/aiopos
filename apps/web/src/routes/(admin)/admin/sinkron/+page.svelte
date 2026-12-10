<script lang="ts">
// "Perlu ditinjau" (US-143, CORE-33): every mutation the server refused or accepted with a flag, across all
// tablets of the business, for the owner and manager (`device.manage`; the server narrows a restricted manager to
// their outlets). One plain sentence per code, links to the order or shift, and "Tandai sudah ditangani" with a
// note. Held data of a revoked tablet is decided on the devices screen, not here.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { Textarea } from "@pos/ui/ui/textarea";
import CheckCircleIcon from "phosphor-svelte/lib/CheckCircle";
import { untrack } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { CursorList } from "#lib/api/cursor-list.svelte.js";
import { session } from "#lib/api/session.svelte.js";
import { fill } from "#lib/catalog/text.js";
import { type PaymentMethodName } from "#lib/payment-methods/rules.js";
import { businessStore } from "#lib/shell/instance.js";
import { ShiftsApi } from "#lib/shifts/api.js";
import { type SyncReview, SyncReviewApi } from "#lib/sync-review/api.js";
import {
  codeText,
  defaultReviewFilter,
  headline,
  isReviewFiltered,
  KNOWN_CODES,
  MAX_NOTE,
  type ReviewFilter,
  resolvedText,
  resultLabel,
  resultVariant,
  reviewLinks,
  reviewProblemText,
  reviewQuery,
  summaryLines,
} from "#lib/sync-review/review.js";
import { dateTimeIn } from "#lib/time.js";
import EmptyState from "#lib/ui/empty-state.svelte";
import PageHeader from "#lib/ui/page-header.svelte";

const m = messages.syncReview;
const f = m.filters;
const api = new SyncReviewApi(makeApiClient(), () => session.businessId);
const list = new CursorList<SyncReview>(reviewProblemText);
const namesApi = new ShiftsApi(makeApiClient(), () => session.businessId);
let methodNames = $state<PaymentMethodName[]>([]);

$effect(() => {
  if (!session.businessId) return;
  void namesApi.paymentMethods().then((r) => {
    if (r.ok) methodNames = r.data.items;
  });
});

let filter = $state<ReviewFilter>(defaultReviewFilter());
let filterError = $state<string | null>(null);
let openCount = $state<number | null>(null);
let open = $state<Record<string, boolean>>({});
let notes = $state<Record<string, string>>({});
let busy = $state<Record<string, boolean>>({});
let rowError = $state<Record<string, string>>({});

const tz = $derived(businessStore.timezone);
const outlets = $derived(businessStore.outlets);
const outletName = $derived(new Map(outlets.map((o) => [o.id, o.name])));

$effect(() => {
  if (!businessStore.ready || !session.businessId) return;
  const current = { ...filter };
  untrack(() => apply(current));
});

function apply(current: ReviewFilter) {
  const q = reviewQuery(current);
  if (!q.ok) {
    filterError = q.error;
    list.clear();
    return;
  }
  filterError = null;
  open = {};
  void list.refresh((cursor) =>
    api.list(q.query, cursor).then((r) => {
      if (!r.ok) return r;
      openCount = r.data.open_count;
      return { ...r, data: { items: r.data.items, next_cursor: r.data.next_cursor } };
    }),
  );
}

async function resolve(item: SyncReview) {
  const note = notes[item.mutation_id] ?? "";
  if (note.trim().length > MAX_NOTE) {
    rowError = { ...rowError, [item.mutation_id]: m.detail.noteTooLong };
    return;
  }
  busy = { ...busy, [item.mutation_id]: true };
  rowError = { ...rowError, [item.mutation_id]: "" };
  const r = await api.resolve(item.mutation_id, note);
  busy = { ...busy, [item.mutation_id]: false };
  if (!r.ok) {
    rowError = { ...rowError, [item.mutation_id]: reviewProblemText(r.problem) };
    return;
  }
  const wasOpen = item.status === "open";
  list.items = list.items.map((x) => (x.mutation_id === item.mutation_id ? r.data : x));
  if (wasOpen && r.data.status === "resolved" && openCount !== null) openCount = Math.max(0, openCount - 1);
}

const forbidden = $derived(list.problem?.status === 403 && list.problem.code !== "outlet_out_of_scope");
const selectClass =
  "h-9 rounded-md border border-input bg-card px-2.5 text-sm outline-none focus-visible:border-ring focus-visible:shadow-ring";
const dateClass =
  "h-9 rounded-md border border-input bg-card px-2.5 font-mono text-sm outline-none focus-visible:border-ring focus-visible:shadow-ring";
</script>

<svelte:head>
  <title>{m.title}</title>
</svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={m.lead}>
    {#snippet actions()}
      {#if openCount !== null}
        <Badge variant={openCount > 0 ? "warning" : "success"} shape="pill" data-testid="review-open-count">
          {openCount > 0 ? fill(m.openCount, { n: String(openCount) }) : m.openNone}
        </Badge>
      {/if}
    {/snippet}
  </PageHeader>

  <section aria-label={f.label} class="grid gap-3 rounded-xl border border-border bg-card p-3">
    <div class="flex flex-wrap items-end gap-3">
      <label class="grid gap-1 text-[13px] font-medium">
        {f.status}
        <select class={selectClass} bind:value={filter.status} data-testid="review-status">
          <option value="open">{m.status.open}</option>
          <option value="resolved">{m.status.resolved}</option>
          <option value="all">{m.status.all}</option>
        </select>
      </label>
      <label class="grid gap-1 text-[13px] font-medium">
        {f.result}
        <select class={selectClass} bind:value={filter.result}>
          <option value="">{f.allResults}</option>
          <option value="rejected">{m.result.rejected}</option>
          <option value="needs_review">{m.result.needs_review}</option>
        </select>
      </label>
      <label class="grid gap-1 text-[13px] font-medium">
        {f.code}
        <select class={selectClass} bind:value={filter.code}>
          <option value="">{f.allCodes}</option>
          {#each KNOWN_CODES as code (code)}<option value={code}>{code}</option>{/each}
        </select>
      </label>
      {#if outlets.length > 1}
        <label class="grid gap-1 text-[13px] font-medium">
          {f.outlet}
          <select class={selectClass} bind:value={filter.outlet}>
            <option value="">{f.allOutlets}</option>
            {#each outlets as outlet (outlet.id)}<option value={outlet.id}>{outlet.name}</option>{/each}
          </select>
        </label>
      {/if}
      <label class="grid gap-1 text-[13px] font-medium">
        {f.from}
        <input type="date" class={dateClass} max={filter.to || undefined} bind:value={filter.from} />
      </label>
      <label class="grid gap-1 text-[13px] font-medium">
        {f.to}
        <input type="date" class={dateClass} min={filter.from || undefined} bind:value={filter.to} />
      </label>
      {#if isReviewFiltered(filter)}
        <Button size="sm" variant="ghost" onclick={() => (filter = defaultReviewFilter())}>{f.reset}</Button>
      {/if}
    </div>
    {#if filterError}<p class="text-[13px] text-destructive-text" role="alert">{filterError}</p>{/if}
  </section>

  {#if list.error && !list.loading}
    {#if forbidden}
      <Alert><AlertDescription>{m.forbidden}</AlertDescription></Alert>
    {:else}
      <Alert variant="destructive" role="alert">
        <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
          {list.error}
          <Button size="sm" variant="outline" onclick={() => apply(filter)}>{messages.common.retry}</Button>
        </AlertDescription>
      </Alert>
    {/if}
  {/if}

  {#if !list.loaded || (list.loading && list.items.length === 0)}
    <div class="grid gap-2" role="status" aria-label={m.loading}>
      {#each [0, 1, 2, 3] as n (n)}<Skeleton class="h-16 w-full" />{/each}
    </div>
  {:else if list.items.length === 0 && !list.error && !filterError}
    <EmptyState icon={CheckCircleIcon} title={isReviewFiltered(filter) ? m.emptyFiltered : m.empty} />
  {:else if list.items.length > 0}
    <ul class="grid gap-2" aria-label={m.title}>
      {#each list.items as item (item.mutation_id)}
        {@const expanded = open[item.mutation_id] ?? false}
        <li class="grid gap-2 rounded-xl border border-border bg-card p-3" data-testid="review-row">
          <div class="flex flex-wrap items-start justify-between gap-x-4 gap-y-2">
            <div class="grid min-w-0 gap-1">
              <div class="flex flex-wrap items-center gap-2">
                <span class="text-[14px] font-medium">{headline(item)}</span>
                <Badge variant={resultVariant(item)} shape="pill">{resultLabel(item)}</Badge>
                {#if item.status === "resolved"}
                  <Badge variant="success" shape="pill">{m.status.resolved}</Badge>
                {/if}
              </div>
              <p class="text-[13px] text-foreground-2">{codeText(item.code)}</p>
              <p class="num text-xs text-muted-foreground">
                {dateTimeIn(item.received_at, tz)} · {item.device_code} {item.device_name}{#if outlets.length > 1}
                  · {outletName.get(item.outlet_id) ?? ""}{/if}{#if item.code} · <span class="font-mono">{item.code}</span>{/if}
              </p>
            </div>
            <Button
              size="sm"
              variant="outline"
              aria-expanded={expanded}
              onclick={() => (open = { ...open, [item.mutation_id]: !expanded })}
            >{expanded ? m.detail.hide : m.detail.show}</Button>
          </div>

          {#if expanded}
            <div class="grid gap-3 border-t border-border pt-3">
              <ul class="grid gap-0.5 text-[13px] text-foreground-2">
                {#each summaryLines(item, tz, methodNames) as line, i (i)}<li>{line}</li>{/each}
              </ul>
              {#if reviewLinks(item).length > 0}
                <div class="flex flex-wrap gap-3 text-[13px]">
                  {#each reviewLinks(item) as link (link.href)}
                    <a class="text-brand-text hover:underline" href={link.href}>{link.label}</a>
                  {/each}
                </div>
              {/if}
              {#if item.status === "resolved"}
                <p class="text-[13px] text-muted-foreground">{resolvedText(item, tz)}</p>
                {#if item.note}<p class="text-[13px]">{item.note}</p>{/if}
              {:else if !item.held}
                <label class="grid gap-1 text-[13px] font-medium">
                  {m.detail.note}
                  <Textarea
                    rows={2}
                    maxlength={MAX_NOTE}
                    placeholder={m.detail.notePlaceholder}
                    value={notes[item.mutation_id] ?? ""}
                    oninput={(e) => (notes = { ...notes, [item.mutation_id]: (e.currentTarget as HTMLTextAreaElement).value })}
                  />
                </label>
                <div class="flex flex-wrap items-center gap-3">
                  <Button size="sm" disabled={busy[item.mutation_id]} onclick={() => resolve(item)} data-testid="review-resolve">
                    {busy[item.mutation_id] ? m.detail.resolving : m.detail.resolve}
                  </Button>
                  {#if rowError[item.mutation_id]}
                    <p class="text-[13px] text-destructive-text" role="alert">{rowError[item.mutation_id]}</p>
                  {/if}
                </div>
              {/if}
            </div>
          {/if}
        </li>
      {/each}
    </ul>
    {#if list.next}
      <Button variant="outline" class="justify-self-center" disabled={list.loading} onclick={() => list.more()}>{messages.common.loadMore}</Button>
    {/if}
  {/if}
</main>

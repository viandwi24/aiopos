<script lang="ts">
// Ulasan pembeli (PAR-10): what buyers left on the digital receipt. The average and the star spread come from the
// server (visible reviews only); a review is never deleted, only hidden with a reason (review.manage).
import { Field } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@pos/ui/ui/dialog";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import StarIcon from "phosphor-svelte/lib/Star";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { fill } from "#lib/catalog/text.js";
import {
  barPercents,
  PAGE_SIZE,
  type Review,
  type ReviewList,
  ReviewsApi,
  reviewsProblemText,
} from "#lib/reviews/api.js";
import SettingSwitch from "#lib/reviews/setting-switch.svelte";
import Stars from "#lib/reviews/stars.svelte";
import { businessStore } from "#lib/shell/instance.js";
import { dateTimeIn } from "#lib/time.js";
import EmptyState from "#lib/ui/empty-state.svelte";
import PageHeader from "#lib/ui/page-header.svelte";
import Panel from "#lib/ui/panel.svelte";
import Select from "#lib/ui/select.svelte";

const m = messages.reviews;
const api = new ReviewsApi(makeApiClient(), () => session.businessId);

const canRead = $derived(session.can("report.view"));
const canHide = $derived(session.can("review.manage"));

let data = $state<ReviewList | null>(null);
let error = $state<string | null>(null);
let loading = $state(true);
let rating = $state("");
let showHidden = $state(false);
let offset = $state(0);
let run = 0;

let hiding = $state<Review | null>(null);
let hideOpen = $state(false);
let reason = $state("");
let hideBusy = $state(false);
let hideError = $state<string | null>(null);

async function load() {
  const mine = ++run;
  loading = true;
  const result = await api.list({
    ...(rating ? { rating: Number(rating) } : {}),
    ...(showHidden ? { include_hidden: true } : {}),
    offset,
  });
  if (mine !== run) return;
  loading = false;
  if (!result.ok) {
    error = reviewsProblemText(result.problem);
    return;
  }
  error = null;
  data = result.data;
}

$effect(() => {
  void [session.businessId, rating, showHidden, offset];
  if (canRead) void load();
});

// A new filter starts at the first page.
function resetPage() {
  offset = 0;
}

function askHide(r: Review) {
  hiding = r;
  reason = "";
  hideError = null;
  hideOpen = true;
}

async function confirmHide(event: SubmitEvent) {
  event.preventDefault();
  if (!hiding || hideBusy) return;
  const text = reason.trim();
  const n = [...text].length;
  if (n < 3 || n > 200) {
    hideError = m.hide.reasonShort;
    return;
  }
  hideBusy = true;
  const result = await api.hide(hiding.id, text);
  hideBusy = false;
  if (!result.ok) {
    hideError = reviewsProblemText(result.problem);
    return;
  }
  hideOpen = false;
  toast.success(m.hide.done);
  void load();
}

const bars = $derived(barPercents(data?.summary.distribution ?? [0, 0, 0, 0, 0]));
const total = $derived(data?.total ?? 0);
const items = $derived(data?.items ?? []);
</script>

<svelte:head>
  <title>{m.title}</title>
</svelte:head>

<main class="grid max-w-4xl gap-[14px]" data-testid="reviews-page">
  <PageHeader title={m.title} lead={m.lead} />

  {#if !canRead}
    <Alert role="alert"><AlertDescription>{m.forbidden}</AlertDescription></Alert>
  {:else}
    <Panel title={m.setting.title}>
      <SettingSwitch onchange={(on) => data && (data = { ...data, enabled: on })} />
    </Panel>

    {#if error}
      <Alert variant="destructive" role="alert">
        <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
          <span>{error}</span>
          <Button variant="outline" size="sm" onclick={load}>{m.retry}</Button>
        </AlertDescription>
      </Alert>
    {/if}

    {#if data === null && loading}
      <div class="grid gap-3" role="status" aria-busy="true" aria-label={m.loading}>
        <Skeleton class="h-28 w-full" />
        <Skeleton class="h-40 w-full" />
      </div>
    {:else if data}
      <Panel title={m.summary.title} testid="reviews-summary">
        <div class="grid gap-4 sm:grid-cols-[160px_1fr] sm:items-center">
          <div class="grid gap-1">
            <p class="text-[13px] text-muted-foreground">{m.summary.average}</p>
            <p class="num text-[34px] leading-none font-medium" data-testid="reviews-average">
              {data.summary.count === 0 ? "–" : data.summary.average.toLocaleString("id-ID", { minimumFractionDigits: 1, maximumFractionDigits: 2 })}
            </p>
            {#if data.summary.count > 0}<Stars value={Math.round(data.summary.average)} />{/if}
            <p class="text-[13px] text-foreground-2" data-testid="reviews-count">
              {data.summary.count === 0 ? m.summary.none : fill(m.summary.count, { n: data.summary.count })}
            </p>
            {#if data.summary.recent_count > 0}
              <p class="text-[13px] text-brand-soft-text" data-testid="reviews-recent">{fill(m.summary.recent, { n: data.summary.recent_count })}</p>
            {/if}
          </div>
          <ul class="grid gap-1.5" aria-label={m.summary.distribution}>
            {#each [5, 4, 3, 2, 1] as star (star)}
              <li class="grid grid-cols-[64px_1fr_32px] items-center gap-2 text-[13px]">
                <span class="text-foreground-2">{fill(m.summary.starRow, { n: star })}</span>
                <span class="h-2 overflow-hidden rounded-full bg-secondary" aria-hidden="true">
                  <span class="block h-full rounded-full bg-primary" style:width="{bars[star - 1]}%"></span>
                </span>
                <span class="num text-right" data-testid={`reviews-dist-${star}`}>{data.summary.distribution[star - 1]}</span>
              </li>
            {/each}
          </ul>
        </div>
      </Panel>

      <Panel title={m.list.title}>
        <div class="flex flex-wrap items-end gap-3">
          <Select label={m.filter.label} bind:value={rating} onchange={resetPage} data-testid="reviews-rating-filter">
            <option value="">{m.filter.all}</option>
            {#each [5, 4, 3, 2, 1] as star (star)}<option value={String(star)}>{fill(m.summary.starRow, { n: star })}</option>{/each}
          </Select>
          <label class="flex items-center gap-2 pb-1.5 text-[13px]">
            <input type="checkbox" bind:checked={showHidden} onchange={resetPage} data-testid="reviews-show-hidden" />
            {m.filter.hidden}
          </label>
        </div>

        {#if items.length === 0}
          <EmptyState icon={StarIcon} title={m.list.empty} description={m.list.emptyLead} testid="reviews-empty" />
        {:else}
          <ul class="grid gap-2" data-testid="reviews-list">
            {#each items as r (r.id)}
              <li class="grid gap-1.5 rounded-lg border border-border p-3 {r.hidden_at ? 'bg-secondary/50' : ''}" data-testid="review-item">
                <div class="flex flex-wrap items-center justify-between gap-2">
                  <div class="flex flex-wrap items-center gap-2">
                    <Stars value={r.rating} />
                    <span class="text-[14px] font-medium">{r.nickname || m.list.anonymous}</span>
                    {#if r.hidden_at}<Badge variant="secondary">{m.list.hiddenBadge}</Badge>{/if}
                  </div>
                  <span class="text-[13px] text-muted-foreground">{dateTimeIn(r.created_at, businessStore.timezone)}</span>
                </div>
                <p class="text-[14px] whitespace-pre-line {r.comment ? '' : 'text-muted-foreground'}">{r.comment || m.list.noComment}</p>
                <div class="flex flex-wrap items-center justify-between gap-2 text-[13px] text-muted-foreground">
                  <span>{fill(m.list.order, { number: r.order_number })}</span>
                  {#if r.hidden_at}
                    <span>{fill(m.list.hiddenWhy, { reason: r.hidden_reason ?? "" })}</span>
                  {:else if canHide}
                    <Button variant="outline" size="sm" onclick={() => askHide(r)} data-testid="review-hide">{m.list.hide}</Button>
                  {/if}
                </div>
              </li>
            {/each}
          </ul>
          <div class="flex flex-wrap items-center justify-between gap-2 text-[13px] text-foreground-2">
            <span class="num">{fill(m.list.page, { from: offset + 1, to: offset + items.length, total })}</span>
            <span class="flex gap-2">
              <Button variant="outline" size="sm" disabled={offset === 0 || loading} onclick={() => (offset = Math.max(0, offset - PAGE_SIZE))}>{m.list.prev}</Button>
              <Button variant="outline" size="sm" disabled={offset + items.length >= total || loading} onclick={() => (offset += PAGE_SIZE)}>{m.list.next}</Button>
            </span>
          </div>
        {/if}
      </Panel>
    {/if}
  {/if}
</main>

<Dialog bind:open={hideOpen}>
  <DialogContent>
    <form class="grid gap-4" onsubmit={confirmHide} novalidate data-testid="review-hide-form">
      <DialogHeader>
        <DialogTitle>{m.hide.title}</DialogTitle>
        <DialogDescription>{m.hide.description}</DialogDescription>
      </DialogHeader>
      {#if hideError}
        <Alert variant="destructive" role="alert"><AlertDescription>{hideError}</AlertDescription></Alert>
      {/if}
      <Field label={m.hide.reason} hint={m.hide.reasonHint} maxlength={200} autocomplete="off" bind:value={reason} data-testid="review-hide-reason" />
      <DialogFooter>
        <Button type="button" variant="outline" onclick={() => (hideOpen = false)}>{m.hide.cancel}</Button>
        <Button type="submit" variant="destructive" disabled={hideBusy} data-testid="review-hide-submit">{hideBusy ? m.hide.working : m.hide.confirm}</Button>
      </DialogFooter>
    </form>
  </DialogContent>
</Dialog>

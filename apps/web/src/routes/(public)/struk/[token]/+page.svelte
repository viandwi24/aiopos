<script lang="ts">
import { PUBLIC_API_URL } from "$app/env/public";
// Digital receipt (P-01, CORE-22). Read only; shows what the paper shows and never the customer's phone number.
// Rendered in the browser (see +page.ts): loading first, then the receipt or why it cannot be shown.

import { formatIDR, ReceiptPreview } from "@pos/ui";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import ClockCounterClockwiseIcon from "phosphor-svelte/lib/ClockCounterClockwise";
import ReceiptIcon from "phosphor-svelte/lib/Receipt";
import WarningCircleIcon from "phosphor-svelte/lib/WarningCircle";
import { messages } from "#lib";
import { fill } from "#lib/catalog/text.js";
import { type ReceiptLoad, receiptData } from "#lib/receipts/view.js";
import BuyerReview from "#lib/reviews/buyer-block.svelte";
import { dateIn } from "#lib/time.js";
import EmptyState from "#lib/ui/empty-state.svelte";
import type { PageProps } from "./$types";

let { data }: PageProps = $props();
const m = messages.receipts;
let result = $state<ReceiptLoad | null>(null);
$effect(() => {
  let live = true;
  result = null;
  data.result.then((r) => {
    if (live) result = r;
  });
  return () => {
    live = false;
  };
});
const receipt = $derived(result?.kind === "ok" ? result.receipt : null);
const initials = (name: string) =>
  name
    .split(/\s+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((w) => w[0]?.toUpperCase() ?? "")
    .join("");
</script>

<svelte:head>
  <title>{receipt ? fill(m.pageTitle, { number: receipt.number }) : m.fallbackTitle}</title>
  <meta name="robots" content="noindex, nofollow" />
  <meta name="referrer" content="no-referrer" />
</svelte:head>

<main class="grid justify-items-center gap-4 py-4" data-testid="public-receipt">
  {#if result === null}
    <div class="grid w-full max-w-sm gap-3" role="status" aria-busy="true" aria-label={m.loading} data-testid="receipt-loading">
      <Skeleton class="mx-auto h-6 w-40" />
      <Skeleton class="h-96 w-full" />
      <span class="sr-only">{m.loading}</span>
    </div>
  {:else if receipt}
    {#if receipt.show_logo && receipt.logo_url}
      <img src={`${PUBLIC_API_URL}${receipt.logo_url}`} alt={receipt.business_name} class="size-16 rounded-lg object-contain" data-testid="receipt-logo-image" referrerpolicy="no-referrer" />
    {:else if receipt.show_logo}
      <span
        class="grid size-12 place-items-center rounded-lg bg-secondary text-[17px] font-semibold text-foreground"
        aria-hidden="true"
        data-testid="receipt-logo">{initials(receipt.business_name)}</span
      >
    {/if}
    <div class="flex flex-wrap items-center justify-center gap-2">
      <Badge variant={receipt.status === "paid" ? "secondary" : "destructive"} data-testid="receipt-status">{m.status[receipt.status]}</Badge>
      <span class="text-[13px] text-muted-foreground">{fill(m.validUntil, { date: dateIn(receipt.expires_at, receipt.time_zone) })}</span>
    </div>
    <ReceiptPreview data={receiptData(receipt)} paper={80} class="max-w-full" />
    {#if receipt.refunded_total > 0}
      <p class="text-[14px] text-foreground-2" data-testid="receipt-refunded">{m.refunded}: {formatIDR(receipt.refunded_total)}</p>
    {/if}
    <p class="max-w-sm text-center text-[13px] text-muted-foreground">{m.lead}</p>
    {#if receipt.review}
      <BuyerReview token={data.token} submitted={receipt.review.submitted} />
    {/if}
  {:else if result.kind === "expired"}
    <EmptyState icon={ClockCounterClockwiseIcon} title={m.expiredTitle} description={m.expired} testid="receipt-expired" />
  {:else if result.kind === "not_found"}
    <EmptyState icon={ReceiptIcon} title={m.notFoundTitle} description={m.notFound} testid="receipt-not-found">
      {#snippet action()}<Button variant="outline" onclick={() => location.reload()}>{m.retry}</Button>{/snippet}
    </EmptyState>
  {:else if result.kind === "rate_limited"}
    <EmptyState icon={WarningCircleIcon} title={m.rateLimitedTitle} description={m.rateLimited} testid="receipt-rate-limited" />
  {:else}
    <EmptyState icon={WarningCircleIcon} title={m.errorTitle} description={m.error} testid="receipt-error">
      {#snippet action()}<Button variant="outline" onclick={() => location.reload()}>{m.retry}</Button>{/snippet}
    </EmptyState>
  {/if}
</main>

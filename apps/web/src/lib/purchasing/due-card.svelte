<script lang="ts">
// The "Hutang jatuh tempo" card of inventory.purchasing, in the owner.home_cards slot: what is overdue and what falls
// due within 7 days. It reads the same summary as the Hutang supplier page, so there is nothing extra to set up.
import { formatIDR } from "@pos/ui";
import { Button } from "@pos/ui/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@pos/ui/ui/card";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { onMount } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { fill } from "../catalog/text.js";
import { PurchasingApi, type Summary } from "./api.js";

const m = messages.purchasing.card;
const api = new PurchasingApi(makeApiClient(), () => session.businessId);

let summary = $state<Summary | null>(null);
let loading = $state(true);
let failed = $state(false);

onMount(async () => {
  const result = await api.summary();
  loading = false;
  if (!result.ok) {
    failed = true;
    return;
  }
  summary = result.data;
});
</script>

<Card data-testid="purchasing-due-card" class="gap-3">
  <CardHeader><CardTitle>{m.title}</CardTitle></CardHeader>
  <CardContent class="grid gap-3">
    {#if loading}
      <Skeleton class="h-12 w-full" aria-label={m.loading} />
    {:else if failed || !summary}
      <p class="text-[14px] text-muted-foreground" role="alert">{m.error}</p>
    {:else}
      {#if summary.overdue_count === 0}
        <p class="text-[14px] text-foreground-2" data-testid="purchasing-due-ok">{m.ok}</p>
      {:else}
        <p class="font-mono text-[28px] leading-tight tracking-[-0.5px] text-destructive-text" data-testid="purchasing-due-overdue">{formatIDR(summary.overdue)}</p>
        <p class="text-[13px] text-destructive-text">{fill(m.overdue, { count: String(summary.overdue_count) })}</p>
      {/if}
      {#if summary.due_soon_count > 0}
        <p class="text-[13px] text-warning-text">{fill(m.soon, { count: String(summary.due_soon_count), total: formatIDR(summary.due_soon) })}</p>
      {/if}
      {#if summary.open_count > 0}
        <Button variant="outline" class="w-fit" href="/admin/pembelian/hutang">{m.open}</Button>
      {/if}
    {/if}
  </CardContent>
</Card>

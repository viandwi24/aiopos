<script lang="ts">
// "Dapur hari ini" in the owner.home_cards slot of fnb.kitchen: tickets, how many wait now, and the average wait.
import { Button } from "@pos/ui/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@pos/ui/ui/card";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { onMount } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { KitchenApi, type KitchenSummary, waitText } from "./api.js";

const m = messages.kitchen.today;
const api = new KitchenApi(makeApiClient(), () => session.businessId);

let summary = $state<KitchenSummary | null>(null);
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

<Card data-testid="kitchen-wait-card" class="gap-3">
  <CardHeader><CardTitle>{m.title}</CardTitle></CardHeader>
  <CardContent class="grid gap-3">
    {#if loading}
      <Skeleton class="h-12 w-full" aria-label={m.loading} />
    {:else if failed || !summary}
      <p class="text-[14px] text-muted-foreground" role="alert">{m.error}</p>
    {:else if summary.tickets === 0}
      <p class="text-[14px] text-foreground-2" data-testid="kitchen-none">{m.none}</p>
    {:else}
      <p class="font-mono text-[28px] leading-tight tracking-[-0.5px]" data-testid="kitchen-average">{waitText(summary.avg_wait_seconds)}</p>
      <p class="text-[13px] text-foreground-2">{m.average} · {summary.tickets} {m.tickets.toLowerCase()} · {summary.waiting} {m.waiting.toLowerCase()}</p>
      <Button variant="outline" class="w-fit" href="/admin/dapur">{m.open}</Button>
    {/if}
  </CardContent>
</Card>

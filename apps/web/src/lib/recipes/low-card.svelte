<script lang="ts">
// The "Bahan menipis" card of fnb.recipes, in the owner.home_cards slot: how many ingredients are low or below zero,
// and the first five. It reads the same list as the Bahan page (`low_only`), so there is nothing extra to set up.
import { Button } from "@pos/ui/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@pos/ui/ui/card";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { onMount } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { fill } from "../catalog/text.js";
import { type Ingredient, RecipesApi } from "./api.js";
import { formatAmount } from "./units.js";

const m = messages.recipes.lowCard;
const api = new RecipesApi(makeApiClient(), () => session.businessId);

let low = $state<Ingredient[]>([]);
let loading = $state(true);
let failed = $state(false);

onMount(async () => {
  const result = await api.ingredients({ lowOnly: true });
  loading = false;
  if (!result.ok) {
    failed = true;
    return;
  }
  low = result.data.items;
});
</script>

<Card data-testid="recipes-low-card" class="gap-3">
  <CardHeader><CardTitle>{m.title}</CardTitle></CardHeader>
  <CardContent class="grid gap-3">
    {#if loading}
      <Skeleton class="h-12 w-full" aria-label={m.loading} />
    {:else if failed}
      <p class="text-[14px] text-muted-foreground" role="alert">{m.error}</p>
    {:else if low.length === 0}
      <p class="text-[14px] text-foreground-2" data-testid="recipes-low-ok">{m.ok}</p>
    {:else}
      <p class="font-mono text-[28px] leading-tight tracking-[-0.5px]" data-testid="recipes-low-count">{fill(m.count, { count: String(low.length) })}</p>
      <ul class="grid gap-1 text-[13px]">
        {#each low.slice(0, 5) as i (i.id)}
          <li class={i.negative ? "text-destructive-text" : "text-warning-text"}>{fill(m.row, { name: i.name, qty: formatAmount(i.on_hand, i.unit) })}</li>
        {/each}
      </ul>
      <Button variant="outline" class="w-fit" href="/admin/bahan-baku">{m.open}</Button>
    {/if}
  </CardContent>
</Card>

<script lang="ts">
// "Per outlet" on the owner's phone (PKG-01): today's net sales and orders of each outlet, from
// `/reports/outlet-comparison`. It draws nothing for a single-outlet business, so that owner sees no extra card.
import { onMount, untrack } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { type OutletComparison, ReportsApi } from "#lib/reports/api.js";
import { businessStore } from "#lib/shell/instance.js";
import { phoneAmount } from "./alerts.js";

let { day }: { day: string } = $props();

const m = messages.owner.byOutlet;
const api = new ReportsApi(makeApiClient(), () => session.businessId);
let data = $state<OutletComparison | null>(null);
let latest = 0;

const multi = $derived(businessStore.outlets.length > 1);

async function load() {
  if (!multi || !day) return;
  const mine = ++latest;
  const answer = await api.outletComparison({ from: day, to: day });
  if (mine !== latest) return;
  data = answer.ok ? answer.data : null;
}

$effect(() => {
  void day;
  void multi;
  untrack(() => void load());
});

onMount(() => {
  const timer = setInterval(() => void load(), 60_000);
  return () => clearInterval(timer);
});
</script>

{#if multi && data && data.outlets.length > 1}
  <section class="grid gap-2 rounded-xl border border-border bg-card p-4" aria-labelledby="owner-outlets" data-testid="owner-by-outlet">
    <h2 id="owner-outlets" class="text-[15px] font-semibold">{m.title}</h2>
    <ul class="grid divide-y divide-border-2">
      {#each data.outlets as o (o.outlet_id)}
        <li class="flex min-h-[48px] items-center justify-between gap-3 py-2">
          <span class="grid gap-0.5">
            <span class="text-[14px] font-medium">{o.outlet_name}</span>
            <span class="num text-xs text-muted-foreground">{o.order_count} {m.orders}</span>
          </span>
          <span class="num text-[16px] font-medium">{phoneAmount(o.net_sales)}</span>
        </li>
      {/each}
    </ul>
  </section>
{/if}

<script lang="ts">
// Pesanan marketplace: orders that came in through the webhook. Not cashier transactions: stock moves, sales reports do not.
import { formatIDR } from "@pos/ui";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { onMount } from "svelte";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import { businessStore } from "../shell/instance.js";
import { dateTimeIn } from "../time.js";
import Panel from "../ui/panel.svelte";
import { type MarketOrder, type MarketplaceApi, marketplaceProblemText } from "./api.js";

let { api, onproblem }: { api: MarketplaceApi; onproblem: (p: unknown) => void } = $props();
const m = messages.marketplace.orders;

let items = $state<MarketOrder[]>([]);
let cursor = $state<string | null>(null);
let loading = $state(true);
let error = $state<string | null>(null);

onMount(() => void load(false));

async function load(more: boolean): Promise<void> {
  loading = true;
  const r = await api.orders(more ? cursor : null);
  loading = false;
  if (!r.ok) {
    if (r.problem.status === 409 || r.problem.status === 403) return onproblem(r.problem);
    error = marketplaceProblemText(r.problem);
    return;
  }
  items = more ? [...items, ...r.data.orders] : r.data.orders;
  cursor = r.data.next_cursor;
}
</script>

<Panel title={m.title} description={m.lead} testid="marketplace-orders">
  {#if error}<p class="text-[13px] text-destructive" role="alert">{error}</p>{/if}
  {#if !loading && items.length === 0}
    <p class="rounded-lg border border-dashed border-border px-4 py-6 text-center text-foreground-2" data-testid="marketplace-orders-empty">{m.empty}</p>
  {:else}
    <div class="overflow-x-auto rounded-lg border border-border">
      <table class="w-full text-[14px]" data-testid="marketplace-orders-table">
        <thead class="text-[12px] text-foreground-2">
          <tr>
            <th class="px-3 py-2 text-start">{m.cols.ref}</th><th class="px-3 py-2 text-start">{m.cols.shop}</th><th class="px-3 py-2 text-start">{m.cols.date}</th>
            <th class="px-3 py-2 text-end">{m.cols.total}</th><th class="px-3 py-2 text-start">{m.cols.status}</th>
          </tr>
        </thead>
        <tbody>
          {#each items as o (o.id)}
            <tr class="border-t border-border-2 align-top" data-testid="marketplace-order">
              <td class="px-3 py-2">
                <p class="num font-medium">{o.external_ref}</p>
                <ul class="text-[12px] text-muted-foreground">
                  {#each o.lines as l (l.id)}<li>{fill(m.lines, { qty: l.qty, name: l.name })}</li>{/each}
                </ul>
              </td>
              <td class="px-3 py-2">{o.shop_name}</td>
              <td class="num px-3 py-2">{dateTimeIn(o.ordered_at, businessStore.timezone)}</td>
              <td class="num px-3 py-2 text-end">{formatIDR(o.total)}</td>
              <td class="px-3 py-2">
                <Badge variant={o.status === "cancelled" ? "outline" : "secondary"}>{m.status[o.status]}</Badge>
                {#if o.status === "cancelled"}<p class="text-[12px] text-muted-foreground">{m.stockReturned}</p>{/if}
                {#if o.unmapped_lines > 0}<p class="text-[12px] text-destructive-text" data-testid="marketplace-unmapped">{fill(m.unmapped, { count: o.unmapped_lines })}</p>{/if}
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
    {#if cursor}<div><Button variant="outline" size="sm" disabled={loading} onclick={() => load(true)}>{m.more}</Button></div>{/if}
  {/if}
</Panel>

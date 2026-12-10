<script lang="ts">
// Core stock next to the numbered units, per barang and outlet, with a plain explanation of the difference. Read only.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import { onMount } from "svelte";
import { messages } from "#lib";
import { type ImeiApi, type ImeiGapRow, imeiProblemText } from "./api.js";

let { api }: { api: ImeiApi } = $props();
const m = messages.imei.gap;

let rows = $state<ImeiGapRow[]>([]);
let onlyGap = $state(false);
let loading = $state(true);
let error = $state<string | null>(null);

onMount(() => void load());

export async function load() {
  loading = true;
  const r = await api.gap(onlyGap);
  loading = false;
  if (!r.ok) {
    error = imeiProblemText(r.problem);
    return;
  }
  error = null;
  rows = r.data.items;
}

const name = (r: ImeiGapRow) => (r.variant_name ? `${r.product_name} · ${r.variant_name}` : r.product_name);
const sign = (gap: string) => (gap !== "0" && !gap.startsWith("-") ? `+${gap}` : gap);
</script>

<section class="grid gap-2" data-testid="imei-gap">
  <h2 class="text-[16px] font-medium">{m.title}</h2>
  <p class="text-[13px] text-muted-foreground">{m.lead}</p>
  <div class="flex flex-wrap items-center gap-3">
    <label class="flex items-center gap-2 text-[13px]">
      <input type="checkbox" bind:checked={onlyGap} onchange={() => void load()} data-testid="imei-gap-only" />
      {m.onlyGap}
    </label>
    <Button variant="ghost" size="sm" onclick={() => void load()}>{m.reload}</Button>
  </div>
  {#if error}
    <Alert variant="destructive" role="alert"><AlertDescription>{error}</AlertDescription></Alert>
  {:else if loading}
    <Skeleton class="h-16 w-full" />
  {:else if rows.length === 0}
    <p class="text-[13px] text-muted-foreground">{onlyGap ? m.empty : m.emptyAll}</p>
  {:else}
    <Table>
      <TableHeader>
        <TableRow>
          <TableHead>{m.product}</TableHead>
          <TableHead>{m.outlet}</TableHead>
          <TableHead class="text-right">{m.core}</TableHead>
          <TableHead class="text-right">{m.units}</TableHead>
          <TableHead class="text-right">{m.returned}</TableHead>
          <TableHead class="text-right">{m.gap}</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {#each rows as r (r.variant_id + r.outlet_id)}
          <TableRow data-testid="imei-gap-row">
            <TableCell>{name(r)}{#if !r.track_stock}<div class="text-[12px] text-muted-foreground">{m.untracked}</div>{/if}</TableCell>
            <TableCell>{r.outlet_name}</TableCell>
            <TableCell class="num text-right">{r.core_qty}</TableCell>
            <TableCell class="num text-right">{r.in_stock}</TableCell>
            <TableCell class="num text-right">{r.returned}</TableCell>
            <TableCell class="num text-right font-medium {r.gap === '0' ? '' : 'text-warning'}">{sign(r.gap)}</TableCell>
          </TableRow>
        {/each}
      </TableBody>
    </Table>
    <p class="text-[12px] text-muted-foreground">{m.returnedNote}</p>
  {/if}
</section>

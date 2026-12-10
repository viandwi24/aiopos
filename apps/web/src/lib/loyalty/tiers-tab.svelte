<script lang="ts">
// Tingkat member: a short list. "Isi tingkat contoh" makes Perunggu, Perak, Emas in one tap.
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import MedalIcon from "phosphor-svelte/lib/Medal";
import { onMount } from "svelte";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import { uuidv7 } from "../ids.js";
import EmptyState from "../ui/empty-state.svelte";
import { type LoyaltyApi, loyaltyProblemText, type Tier } from "./api.js";
import { multiplierText, SAMPLE_TIERS } from "./pure.js";
import TierSheet from "./tier-sheet.svelte";

let { api, canManage, onproblem }: { api: LoyaltyApi; canManage: boolean; onproblem: (p: unknown) => void } =
  $props();
const s = messages.loyalty.tiers;

let items = $state<Tier[]>([]);
let loading = $state(true);
let sheetOpen = $state(false);
let editing = $state<Tier | null>(null);
let busy = $state(false);

onMount(() => void load());

async function load() {
  loading = true;
  const result = await api.tiers();
  loading = false;
  if (!result.ok) {
    onproblem(result.problem);
    return;
  }
  items = result.data.items;
}

function openAdd() {
  editing = null;
  sheetOpen = true;
}
function openEdit(t: Tier) {
  editing = t;
  sheetOpen = true;
}

async function archive(t: Tier) {
  const result = await api.updateTier(t.id, {
    name: t.name,
    min_points: t.min_points,
    earn_multiplier_bp: t.earn_multiplier_bp,
    archived: true,
  });
  if (!result.ok) {
    toast.error(loyaltyProblemText(result.problem));
    return;
  }
  toast.success(fill(s.archived, { name: t.name }));
  void load();
}

async function addSamples() {
  if (busy) return;
  busy = true;
  for (const t of SAMPLE_TIERS) {
    const result = await api.createTier({ id: uuidv7(), ...t });
    // A tier with the same starting points already there is fine: the rest are still added.
    if (!result.ok && result.problem.code !== "loyalty_tier_taken") {
      toast.error(loyaltyProblemText(result.problem));
      break;
    }
  }
  busy = false;
  toast.success(s.sampleDone);
  void load();
}
</script>

<div class="grid gap-[14px]" data-testid="loyalty-tiers">
  <div class="flex flex-wrap items-center justify-between gap-3">
    <p class="max-w-xl text-[14px] text-foreground-2">{s.lead}</p>
    {#if canManage && items.length > 0}<Button onclick={openAdd} data-testid="tier-add">{s.add}</Button>{/if}
  </div>
  {#if loading}
    <div class="grid gap-2"><Skeleton class="h-9" /><Skeleton class="h-9" /></div>
  {:else if items.length === 0}
    <EmptyState icon={MedalIcon} title={s.empty} description={s.emptyLead} testid="tiers-empty">
      {#snippet action()}
        {#if canManage}
          <Button onclick={addSamples} disabled={busy} data-testid="tier-sample">{s.sample}</Button>
          <Button variant="outline" onclick={openAdd}>{s.add}</Button>
        {/if}
      {/snippet}
    </EmptyState>
  {:else}
    <Table data-testid="tier-table">
      <TableHeader>
        <TableRow><TableHead>{s.name}</TableHead><TableHead>{s.minPoints}</TableHead><TableHead>{s.multiplier}</TableHead>{#if canManage}<TableHead class="text-end">&nbsp;</TableHead>{/if}</TableRow>
      </TableHeader>
      <TableBody>
        {#each items as t (t.id)}
          <TableRow>
            <TableCell class="font-medium">{t.name}</TableCell>
            <TableCell class="num">{t.min_points}</TableCell>
            <TableCell class="num">{fill(s.multiplierOf, { value: multiplierText(t.earn_multiplier_bp) })}</TableCell>
            {#if canManage}
              <TableCell class="text-end">
                <Button variant="ghost" size="sm" onclick={() => openEdit(t)}>{s.edit}</Button>
                <Button variant="ghost" size="sm" onclick={() => archive(t)}>{s.archive}</Button>
              </TableCell>
            {/if}
          </TableRow>
        {/each}
      </TableBody>
    </Table>
  {/if}
</div>
<TierSheet bind:open={sheetOpen} tier={editing} {api} onsaved={load} />

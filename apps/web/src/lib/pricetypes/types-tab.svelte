<script lang="ts">
// Tipe: a short list. "Isi tipe contoh" makes Reseller and Grosir in one tap.
import { Button } from "@pos/ui/ui/button";
import { Input } from "@pos/ui/ui/input";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import UsersThreeIcon from "phosphor-svelte/lib/UsersThree";
import { onMount } from "svelte";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import { uuidv7 } from "../ids.js";
import EmptyState from "../ui/empty-state.svelte";
import { type PriceType, type PriceTypesApi, priceTypesProblemText } from "./api.js";

let {
  api,
  canManage,
  onproblem,
}: { api: PriceTypesApi; canManage: boolean; onproblem: (p: unknown) => void } = $props();
const s = messages.pricetypes.types;

let items = $state<PriceType[]>([]);
let loading = $state(true);
let name = $state("");
let busy = $state(false);

onMount(() => void load());

async function load() {
  loading = true;
  const result = await api.types();
  loading = false;
  if (!result.ok) {
    onproblem(result.problem);
    return;
  }
  items = result.data.items;
}

async function add(text: string) {
  const n = text.trim();
  if (!n || busy) return;
  busy = true;
  const result = await api.createType({ id: uuidv7(), name: n, sort: items.length });
  busy = false;
  if (!result.ok) {
    toast.error(priceTypesProblemText(result.problem));
    return;
  }
  name = "";
  toast.success(fill(s.added, { name: n }));
  void load();
}

async function addSamples() {
  for (const n of ["Reseller", "Grosir"]) {
    if (!items.some((t) => t.name.toLowerCase() === n.toLowerCase())) await add(n);
  }
  toast.success(s.sampleDone);
}

async function archive(t: PriceType) {
  const result = await api.updateType(t.id, { name: t.name, sort: t.sort, archived: true });
  if (!result.ok) {
    toast.error(priceTypesProblemText(result.problem));
    return;
  }
  toast.success(fill(s.archived, { name: t.name }));
  void load();
}
</script>

<div class="grid gap-[14px]" data-testid="pricetypes-types">
  <p class="max-w-xl text-[14px] text-foreground-2">{s.lead}</p>
  {#if canManage}
    <form class="flex max-w-md items-center gap-2" onsubmit={(e) => { e.preventDefault(); void add(name); }}>
      <Input bind:value={name} placeholder={s.namePlaceholder} maxlength={40} aria-label={s.name} data-testid="type-name" />
      <Button type="submit" disabled={busy || name.trim() === ""} data-testid="type-add">{s.add}</Button>
    </form>
  {/if}
  {#if loading}
    <div class="grid gap-2"><Skeleton class="h-9" /><Skeleton class="h-9" /></div>
  {:else if items.length === 0}
    <EmptyState icon={UsersThreeIcon} title={s.empty} description={s.emptyLead} testid="types-empty">
      {#snippet action()}
        {#if canManage}<Button onclick={addSamples} disabled={busy} data-testid="type-sample">{s.sample}</Button>{/if}
      {/snippet}
    </EmptyState>
  {:else}
    <Table data-testid="type-table">
      <TableHeader>
        <TableRow><TableHead>{s.name}</TableHead><TableHead>{s.customers}</TableHead><TableHead>{s.prices}</TableHead>{#if canManage}<TableHead class="text-end">&nbsp;</TableHead>{/if}</TableRow>
      </TableHeader>
      <TableBody>
        {#each items as t (t.id)}
          <TableRow>
            <TableCell class="font-medium">{t.name}</TableCell>
            <TableCell class="num">{t.customer_count}</TableCell>
            <TableCell class="num">{t.price_count}</TableCell>
            {#if canManage}<TableCell class="text-end"><Button variant="ghost" size="sm" onclick={() => archive(t)}>{s.archive}</Button></TableCell>{/if}
          </TableRow>
        {/each}
      </TableBody>
    </Table>
  {/if}
</div>

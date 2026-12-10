<script lang="ts">
// Hadiah barang (PAR-12): items points can buy. The cashier offers them when the customer's points cover the cost.
import { Field } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Sheet, SheetContent, SheetHeader, SheetTitle } from "@pos/ui/ui/sheet";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import GiftIcon from "phosphor-svelte/lib/Gift";
import { onMount } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "../api/client.js";
import { session } from "../api/session.svelte.js";
import { CatalogApi } from "../catalog/api.js";
import { fill } from "../catalog/text.js";
import { uuidv7 } from "../ids.js";
import EmptyState from "../ui/empty-state.svelte";
import Select from "../ui/select.svelte";
import { type LoyaltyApi, loyaltyProblemText, type Reward } from "./api.js";
import { parseWhole } from "./pure.js";

let { api, canManage, onproblem }: { api: LoyaltyApi; canManage: boolean; onproblem: (p: unknown) => void } =
  $props();
const s = messages.loyalty.rewards;
const catalog = new CatalogApi(makeApiClient(), () => session.businessId);

let items = $state<Reward[]>([]);
let variants = $state<{ id: string; label: string }[]>([]);
let loading = $state(true);
let open = $state(false);
let editing = $state<Reward | null>(null);
let name = $state("");
let variantId = $state("");
let cost = $state("");
let formError = $state<string | null>(null);
let busy = $state(false);

onMount(() => {
  void load();
  void (async () => {
    const p = await catalog.listProducts();
    if (!p.ok) return;
    variants = (p.data.items ?? []).flatMap((x) =>
      (x.variants ?? []).map((v) => ({ id: v.id, label: v.name ? `${x.name} · ${v.name}` : x.name })),
    );
  })();
});

async function load() {
  loading = true;
  const result = await api.rewards();
  loading = false;
  if (!result.ok) {
    onproblem(result.problem);
    return;
  }
  items = result.data.items;
}

function openAdd() {
  editing = null;
  name = "";
  variantId = "";
  cost = "";
  formError = null;
  open = true;
}

function openEdit(r: Reward) {
  editing = r;
  name = r.name;
  variantId = r.variant_id;
  cost = String(r.points_cost);
  formError = null;
  open = true;
}

async function submit(event: SubmitEvent) {
  event.preventDefault();
  if (busy) return;
  const c = parseWhole(cost);
  const trimmed = name.trim();
  if (trimmed === "" || [...trimmed].length > 60 || variantId === "" || c === null || c < 1) {
    formError = s.invalid;
    return;
  }
  busy = true;
  const body = { name: trimmed, variant_id: variantId, points_cost: c, active: editing?.active ?? true };
  const result = editing
    ? await api.updateReward(editing.id, { ...body, archived: false })
    : await api.createReward({ id: uuidv7(), ...body });
  busy = false;
  if (!result.ok) {
    formError = loyaltyProblemText(result.problem);
    return;
  }
  toast.success(fill(s.saved, { name: trimmed }));
  open = false;
  void load();
}

async function change(r: Reward, patch: { active?: boolean; archived?: boolean }) {
  const result = await api.updateReward(r.id, {
    name: r.name,
    variant_id: r.variant_id,
    points_cost: r.points_cost,
    active: patch.active ?? r.active,
    archived: patch.archived ?? false,
  });
  if (!result.ok) {
    toast.error(loyaltyProblemText(result.problem));
    return;
  }
  if (patch.archived) toast.success(fill(s.archived, { name: r.name }));
  void load();
}
</script>

<div class="grid gap-[14px]" data-testid="loyalty-rewards">
  <div class="flex flex-wrap items-center justify-between gap-3">
    <p class="max-w-xl text-[14px] text-foreground-2">{s.lead}</p>
    {#if canManage && items.length > 0}<Button onclick={openAdd} data-testid="reward-add">{s.add}</Button>{/if}
  </div>
  {#if loading}
    <div class="grid gap-2"><Skeleton class="h-9" /><Skeleton class="h-9" /></div>
  {:else if items.length === 0}
    <EmptyState icon={GiftIcon} title={s.empty} description={s.emptyLead} testid="rewards-empty">
      {#snippet action()}{#if canManage}<Button onclick={openAdd}>{s.add}</Button>{/if}{/snippet}
    </EmptyState>
  {:else}
    <Table data-testid="reward-table">
      <TableHeader>
        <TableRow><TableHead>{s.name}</TableHead><TableHead>{s.item}</TableHead><TableHead class="text-end">{s.cost}</TableHead>{#if canManage}<TableHead class="text-end">&nbsp;</TableHead>{/if}</TableRow>
      </TableHeader>
      <TableBody>
        {#each items as r (r.id)}
          <TableRow data-testid="reward-row">
            <TableCell class="font-medium">{r.name}{#if !r.active}<Badge variant="outline" class="ms-2">{s.off}</Badge>{/if}</TableCell>
            <TableCell>{r.variant_name ? `${r.product_name} · ${r.variant_name}` : r.product_name}</TableCell>
            <TableCell class="num text-end">{r.points_cost}</TableCell>
            {#if canManage}
              <TableCell class="text-end">
                <Button variant="ghost" size="sm" onclick={() => change(r, { active: !r.active })}>{r.active ? s.off : s.on}</Button>
                <Button variant="ghost" size="sm" onclick={() => openEdit(r)}>{s.edit}</Button>
                <Button variant="ghost" size="sm" onclick={() => change(r, { archived: true })}>{s.archive}</Button>
              </TableCell>
            {/if}
          </TableRow>
        {/each}
      </TableBody>
    </Table>
  {/if}
</div>

<Sheet bind:open>
  <SheetContent side="right" class="overflow-y-auto sm:max-w-md">
    <SheetHeader><SheetTitle>{editing ? s.editTitle : s.addTitle}</SheetTitle></SheetHeader>
    <form class="grid content-start gap-4 px-[22px] pb-[22px]" onsubmit={submit} novalidate data-testid="reward-form">
      {#if formError}<Alert variant="destructive" role="alert"><AlertDescription>{formError}</AlertDescription></Alert>{/if}
      <Field label={s.name} placeholder={s.namePlaceholder} maxlength={60} autocomplete="off" bind:value={name} data-testid="reward-name" />
      <Select label={s.item} bind:value={variantId} data-testid="reward-variant">
        <option value="">-</option>
        {#each variants as v (v.id)}<option value={v.id}>{v.label}</option>{/each}
      </Select>
      <Field label={s.cost} inputmode="numeric" autocomplete="off" class="[&_input]:font-mono" bind:value={cost} data-testid="reward-cost" />
      <div class="flex justify-end gap-2">
        <Button type="button" variant="outline" onclick={() => (open = false)}>{messages.common.cancel}</Button>
        <Button type="submit" disabled={busy} data-testid="reward-submit">{busy ? messages.common.saving : s.save}</Button>
      </div>
    </form>
  </SheetContent>
</Sheet>

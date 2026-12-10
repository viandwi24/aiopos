<script lang="ts">
// Promo berjadwal: a list with an on/off switch per row. The cashier offers the best applicable one in one tap.
import { formatIDR } from "@pos/ui";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import TagIcon from "phosphor-svelte/lib/Tag";
import { onMount } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "../api/client.js";
import { session } from "../api/session.svelte.js";
import { CatalogApi } from "../catalog/api.js";
import { fill } from "../catalog/text.js";
import EmptyState from "../ui/empty-state.svelte";
import { type LoyaltyApi, loyaltyProblemText, type Promo, type PromoInput } from "./api.js";
import PromoFilePanel from "./promo-file-panel.svelte";
import PromoSheet from "./promo-sheet.svelte";
import { ALL_DAYS, bpToPercent, formatTime } from "./pure.js";

let { api, canManage, onproblem }: { api: LoyaltyApi; canManage: boolean; onproblem: (p: unknown) => void } =
  $props();
const s = messages.loyalty.promos;
const catalog = new CatalogApi(makeApiClient(), () => session.businessId);

let items = $state<Promo[]>([]);
let categories = $state<{ id: string; name: string }[]>([]);
let products = $state<{ id: string; name: string }[]>([]);
let loading = $state(true);
let sheetOpen = $state(false);
let editing = $state<Promo | null>(null);

onMount(() => {
  void load();
  void loadTargets();
});

async function load() {
  loading = true;
  const result = await api.promos();
  loading = false;
  if (!result.ok) {
    onproblem(result.problem);
    return;
  }
  items = result.data.items;
}

// Targets only fill the two pickers of the editor; a failure leaves them empty ("semua").
async function loadTargets() {
  const [c, p] = await Promise.all([catalog.listCategories(), catalog.listProducts()]);
  if (c.ok) categories = (c.data.items ?? []).map((x) => ({ id: x.id, name: x.name }));
  if (p.ok) products = (p.data.items ?? []).map((x) => ({ id: x.id, name: x.name }));
}

function bodyOf(p: Promo): Omit<PromoInput, "archived"> {
  return {
    name: p.name,
    active: p.active,
    starts_on: p.starts_on,
    ends_on: p.ends_on,
    days_mask: p.days_mask,
    start_minute: p.start_minute,
    end_minute: p.end_minute,
    min_subtotal: p.min_subtotal,
    members_only: p.members_only,
    scope: p.scope,
    category_id: p.category_id,
    product_id: p.product_id,
    reward_kind: p.reward_kind,
    reward_value: p.reward_value,
  };
}

async function toggle(p: Promo) {
  const result = await api.updatePromo(p.id, { ...bodyOf(p), active: !p.active });
  if (!result.ok) {
    toast.error(loyaltyProblemText(result.problem));
    return;
  }
  void load();
}

async function archive(p: Promo) {
  const result = await api.updatePromo(p.id, { ...bodyOf(p), archived: true });
  if (!result.ok) {
    toast.error(loyaltyProblemText(result.problem));
    return;
  }
  toast.success(fill(s.archived, { name: p.name }));
  void load();
}

function openAdd() {
  editing = null;
  sheetOpen = true;
}
function openEdit(p: Promo) {
  editing = p;
  sheetOpen = true;
}

function rewardText(p: Promo): string {
  return p.reward_kind === "percent" ? `${bpToPercent(p.reward_value)}%` : formatIDR(p.reward_value);
}

function whenText(p: Promo): string {
  const parts: string[] = [];
  parts.push(
    p.days_mask === ALL_DAYS
      ? s.everyDay
      : s.dayNames.filter((_, i) => (p.days_mask & (1 << i)) !== 0).join(", "),
  );
  if (p.start_minute !== null && p.end_minute !== null)
    parts.push(`${formatTime(p.start_minute)}-${formatTime(p.end_minute)}`);
  if (p.starts_on || p.ends_on) parts.push(`${p.starts_on ?? ""} - ${p.ends_on ?? ""}`);
  return parts.join(" · ");
}
</script>

<div class="grid gap-[14px]" data-testid="loyalty-promos">
  <div class="flex flex-wrap items-center justify-between gap-3">
    <p class="max-w-xl text-[14px] text-foreground-2">{s.lead}</p>
    {#if canManage && items.length > 0}<Button onclick={openAdd} data-testid="promo-add">{s.add}</Button>{/if}
  </div>
  {#if loading}
    <div class="grid gap-2"><Skeleton class="h-9" /><Skeleton class="h-9" /></div>
  {:else if items.length === 0}
    <EmptyState icon={TagIcon} title={s.empty} description={s.emptyLead} testid="promos-empty">
      {#snippet action()}{#if canManage}<Button onclick={openAdd}>{s.add}</Button>{/if}{/snippet}
    </EmptyState>
  {:else}
    <Table data-testid="promo-table">
      <TableHeader>
        <TableRow><TableHead>{s.name}</TableHead><TableHead>{s.when}</TableHead><TableHead>{s.reward}</TableHead><TableHead>&nbsp;</TableHead>{#if canManage}<TableHead class="text-end">&nbsp;</TableHead>{/if}</TableRow>
      </TableHeader>
      <TableBody>
        {#each items as p (p.id)}
          <TableRow>
            <TableCell class="font-medium">{p.name}</TableCell>
            <TableCell class="text-[13px] text-foreground-2">{whenText(p)}</TableCell>
            <TableCell class="num">{rewardText(p)} <span class="text-[12px] text-muted-foreground">{p.scope === "order" ? s.summaryOrder : s.summaryItems}</span></TableCell>
            <TableCell><Badge variant={p.active ? "success" : "secondary"}>{p.active ? s.on : s.off}</Badge></TableCell>
            {#if canManage}
              <TableCell class="text-end">
                <Button variant="ghost" size="sm" onclick={() => toggle(p)}>{p.active ? s.toggleOff : s.toggleOn}</Button>
                <Button variant="ghost" size="sm" onclick={() => openEdit(p)}>{s.edit}</Button>
                <Button variant="ghost" size="sm" onclick={() => archive(p)}>{s.archive}</Button>
              </TableCell>
            {/if}
          </TableRow>
        {/each}
      </TableBody>
    </Table>
  {/if}
  {#if canManage}<PromoFilePanel {api} onchanged={load} />{/if}
</div>
<PromoSheet bind:open={sheetOpen} promo={editing} {api} {categories} {products} onsaved={load} />

<script lang="ts">
// Poin per barang (PAR-12): rules "2 poin tiap gelas kopi" or "1 poin tiap Rp5.000" for a product or a category.
// Without any rule points come from the order total as before; the list says so.
import { Field, formatIDR, SegmentedControl } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Sheet, SheetContent, SheetHeader, SheetTitle } from "@pos/ui/ui/sheet";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import CoinsIcon from "phosphor-svelte/lib/Coins";
import { onMount } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "../api/client.js";
import { session } from "../api/session.svelte.js";
import { CatalogApi } from "../catalog/api.js";
import { fill } from "../catalog/text.js";
import { uuidv7 } from "../ids.js";
import EmptyState from "../ui/empty-state.svelte";
import Select from "../ui/select.svelte";
import { type LoyaltyApi, loyaltyProblemText, type PointRule } from "./api.js";
import { parseWhole } from "./pure.js";

let { api, canManage, onproblem }: { api: LoyaltyApi; canManage: boolean; onproblem: (p: unknown) => void } =
  $props();
const s = messages.loyalty.rules;
const catalog = new CatalogApi(makeApiClient(), () => session.businessId);

let items = $state<PointRule[]>([]);
let categories = $state<{ id: string; name: string }[]>([]);
let products = $state<{ id: string; name: string }[]>([]);
let loading = $state(true);
let open = $state(false);
let editing = $state<PointRule | null>(null);
let scope = $state<"category" | "product">("category");
let target = $state("");
let mode = $state<"per_unit" | "per_amount">("per_unit");
let points = $state("");
let amount = $state("");
let formError = $state<string | null>(null);
let busy = $state(false);

onMount(() => {
  void load();
  void (async () => {
    const [c, p] = await Promise.all([catalog.listCategories(), catalog.listProducts()]);
    if (c.ok) categories = (c.data.items ?? []).map((x) => ({ id: x.id, name: x.name }));
    if (p.ok) products = (p.data.items ?? []).map((x) => ({ id: x.id, name: x.name }));
  })();
});

async function load() {
  loading = true;
  const result = await api.pointRules();
  loading = false;
  if (!result.ok) {
    onproblem(result.problem);
    return;
  }
  items = result.data.items;
}

function openAdd() {
  editing = null;
  scope = "category";
  target = "";
  mode = "per_unit";
  points = "";
  amount = "";
  formError = null;
  open = true;
}

function openEdit(r: PointRule) {
  editing = r;
  scope = r.scope;
  target = r.product_id ?? r.category_id ?? "";
  mode = r.mode;
  points = String(r.points);
  amount = r.amount ? String(r.amount) : "";
  formError = null;
  open = true;
}

function summary(r: PointRule): string {
  return r.mode === "per_unit"
    ? fill(s.summaryUnit, { points: String(r.points) })
    : fill(s.summaryAmount, { points: String(r.points), amount: formatIDR(r.amount ?? 0) });
}

async function submit(event: SubmitEvent) {
  event.preventDefault();
  if (busy) return;
  const p = parseWhole(points);
  const a = mode === "per_amount" ? parseWhole(amount) : null;
  if (
    (!editing && target === "") ||
    p === null ||
    p < 1 ||
    (mode === "per_amount" && (a === null || a < 1))
  ) {
    formError = s.invalid;
    return;
  }
  busy = true;
  const common = { mode, points: p, amount: a, active: editing?.active ?? true };
  const result = editing
    ? await api.updatePointRule(editing.id, { ...common, archived: false })
    : await api.createPointRule({
        id: uuidv7(),
        scope,
        product_id: scope === "product" ? target : null,
        category_id: scope === "category" ? target : null,
        ...common,
      });
  busy = false;
  if (!result.ok) {
    formError = loyaltyProblemText(result.problem);
    return;
  }
  toast.success(s.saved);
  open = false;
  void load();
}

async function change(r: PointRule, patch: { active?: boolean; archived?: boolean }) {
  const result = await api.updatePointRule(r.id, {
    mode: r.mode,
    points: r.points,
    amount: r.amount,
    active: patch.active ?? r.active,
    archived: patch.archived ?? false,
  });
  if (!result.ok) {
    toast.error(loyaltyProblemText(result.problem));
    return;
  }
  if (patch.archived) toast.success(fill(s.archived, { name: r.target_name }));
  void load();
}

const scopeOptions = [
  { value: "category" as const, label: s.scopeCategory },
  { value: "product" as const, label: s.scopeProduct },
];
const modeOptions = [
  { value: "per_unit" as const, label: s.perUnit },
  { value: "per_amount" as const, label: s.perAmount },
];
</script>

<div class="grid gap-[14px]" data-testid="loyalty-rules">
  <div class="flex flex-wrap items-center justify-between gap-3">
    <p class="max-w-xl text-[14px] text-foreground-2">{s.lead}</p>
    {#if canManage && items.length > 0}<Button onclick={openAdd} data-testid="rule-add">{s.add}</Button>{/if}
  </div>
  {#if loading}
    <div class="grid gap-2"><Skeleton class="h-9" /><Skeleton class="h-9" /></div>
  {:else if items.length === 0}
    <EmptyState icon={CoinsIcon} title={s.empty} description={s.emptyLead} testid="rules-empty">
      {#snippet action()}{#if canManage}<Button onclick={openAdd}>{s.add}</Button>{/if}{/snippet}
    </EmptyState>
  {:else}
    <Table data-testid="rule-table">
      <TableHeader>
        <TableRow><TableHead>{s.target}</TableHead><TableHead>{s.mode}</TableHead>{#if canManage}<TableHead class="text-end">&nbsp;</TableHead>{/if}</TableRow>
      </TableHeader>
      <TableBody>
        {#each items as r (r.id)}
          <TableRow data-testid="rule-row">
            <TableCell class="font-medium">{r.target_name}<span class="ms-2 text-[12px] text-muted-foreground">{r.scope === "category" ? s.scopeCategory : s.scopeProduct}</span>{#if !r.active}<Badge variant="outline" class="ms-2">{s.off}</Badge>{/if}</TableCell>
            <TableCell class="num">{summary(r)}</TableCell>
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
    <p class="text-[13px] text-muted-foreground">{s.hint}</p>
  {/if}
</div>

<Sheet bind:open>
  <SheetContent side="right" class="overflow-y-auto sm:max-w-md">
    <SheetHeader><SheetTitle>{editing ? s.editTitle : s.addTitle}</SheetTitle></SheetHeader>
    <form class="grid content-start gap-4 px-[22px] pb-[22px]" onsubmit={submit} novalidate data-testid="rule-form">
      {#if formError}<Alert variant="destructive" role="alert"><AlertDescription>{formError}</AlertDescription></Alert>{/if}
      {#if !editing}
        <div class="grid gap-1.5">
          <span class="text-[13px] font-medium">{s.scope}</span>
          <SegmentedControl size="compact" label={s.scope} options={scopeOptions} value={scope} onchange={(v: "category" | "product") => { scope = v; target = ""; }} testid="rule-scope" />
        </div>
        <Select label={scope === "category" ? s.scopeCategory : s.scopeProduct} bind:value={target} data-testid="rule-target">
          <option value="">{s.pick}</option>
          {#each scope === "category" ? categories : products as t (t.id)}<option value={t.id}>{t.name}</option>{/each}
        </Select>
      {:else}
        <p class="text-[14px] font-medium">{editing.target_name}</p>
      {/if}
      <div class="grid gap-1.5">
        <span class="text-[13px] font-medium">{s.mode}</span>
        <SegmentedControl size="compact" label={s.mode} options={modeOptions} value={mode} onchange={(v: "per_unit" | "per_amount") => (mode = v)} testid="rule-mode" />
      </div>
      <Field label={s.points} inputmode="numeric" autocomplete="off" class="[&_input]:font-mono" bind:value={points} data-testid="rule-points" />
      {#if mode === "per_amount"}
        <Field label={s.amount} inputmode="numeric" autocomplete="off" class="[&_input]:font-mono" bind:value={amount} data-testid="rule-amount" />
      {/if}
      <div class="flex justify-end gap-2">
        <Button type="button" variant="outline" onclick={() => (open = false)}>{messages.common.cancel}</Button>
        <Button type="submit" disabled={busy} data-testid="rule-submit">{busy ? messages.common.saving : s.save}</Button>
      </div>
    </form>
  </SheetContent>
</Sheet>

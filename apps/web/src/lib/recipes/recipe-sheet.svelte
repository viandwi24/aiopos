<script lang="ts">
// The recipe of one menu (variant), for one portion: rows of ingredient + whole quantity. A menu with no recipe opens
// with one empty row, so the first recipe is: pick, type a number, save. The HPP preview is the same integer sum as
// the server's (units.ts hppOf).
import { formatIDR } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { Input } from "@pos/ui/ui/input";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@pos/ui/ui/sheet";
import { toast } from "@pos/ui/ui/sonner";
import XIcon from "phosphor-svelte/lib/X";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import Select from "../ui/select.svelte";
import { type HppRow, type Ingredient, type RecipesApi, recipesProblemText } from "./api.js";
import { hppOf, parseWhole } from "./units.js";

type Props = {
  open: boolean;
  menu: HppRow | null;
  ingredients: Ingredient[];
  api: RecipesApi;
  onsaved: () => void;
};
let { open = $bindable(), menu, ingredients, api, onsaved }: Props = $props();

const m = messages.recipes;
const r = m.recipes;

type Row = { key: number; ingredient: string; qty: string };
let rows = $state<Row[]>([]);
let formError = $state<string | null>(null);
let rowErrors = $state<Record<number, string>>({});
let busy = $state(false);
let loading = $state(false);
let shownFor = $state<string | null>(null);
let seq = 0;

const byId = $derived(new Map(ingredients.map((i) => [i.id, i])));
const preview = $derived.by(() => {
  const lines: { qty: number; cost_per_k: number }[] = [];
  let priced = true;
  for (const row of rows) {
    const ing = byId.get(row.ingredient);
    const qty = parseWhole(row.qty);
    if (!ing || qty === null || qty === 0) continue;
    if (ing.cost_per_k === null || ing.cost_per_k === 0) priced = false;
    lines.push({ qty, cost_per_k: ing.cost_per_k ?? 0 });
  }
  return lines.length === 0 ? null : { hpp: hppOf(lines), priced };
});

function blank(): Row {
  return { key: ++seq, ingredient: "", qty: "" };
}

$effect(() => {
  if (!open) {
    shownFor = null;
    return;
  }
  const key = menu?.variant_id ?? "";
  if (shownFor === key || !menu) return;
  shownFor = key;
  formError = null;
  rowErrors = {};
  rows = [blank()];
  loading = true;
  void api.recipe(menu.variant_id).then((res) => {
    if (shownFor !== key) return;
    loading = false;
    if (!res.ok) {
      formError = recipesProblemText(res.problem);
      return;
    }
    if (res.data.lines.length > 0)
      rows = res.data.lines.map((l) => ({ key: ++seq, ingredient: l.ingredient_id, qty: String(l.qty) }));
  });
});

function unitOf(id: string): string {
  const ing = byId.get(id);
  return ing ? m.units[ing.unit] : "";
}

async function submit(event: SubmitEvent) {
  event.preventDefault();
  if (!menu || busy) return;
  formError = null;
  const bad: Record<number, string> = {};
  const seen = new Set<string>();
  const lines: { ingredient_id: string; qty: number }[] = [];
  for (const row of rows) {
    if (row.ingredient === "" && row.qty.trim() === "") continue; // an untouched row is not a line
    const qty = parseWhole(row.qty);
    if (row.ingredient === "" || qty === null || qty === 0) bad[row.key] = r.invalidQty;
    else if (seen.has(row.ingredient)) bad[row.key] = r.duplicate;
    else {
      seen.add(row.ingredient);
      lines.push({ ingredient_id: row.ingredient, qty });
    }
  }
  rowErrors = bad;
  if (Object.keys(bad).length > 0) return;
  busy = true;
  const res = await api.setRecipe(menu.variant_id, lines);
  busy = false;
  if (!res.ok) {
    formError = recipesProblemText(res.problem);
    return;
  }
  toast.success(fill(r.saved, { name: menu.product_name }));
  open = false;
  onsaved();
}
</script>

<Sheet bind:open>
  <SheetContent side="right" class="overflow-y-auto sm:max-w-lg">
    <SheetHeader>
      <SheetTitle>{menu ? fill(r.title, { name: menu.variant_name ? `${menu.product_name} · ${menu.variant_name}` : menu.product_name }) : ""}</SheetTitle>
      <SheetDescription>{r.lead}</SheetDescription>
    </SheetHeader>
    {#if menu}
      <form class="grid content-start gap-4 px-[22px] pb-[22px]" onsubmit={submit} novalidate data-testid="recipe-form">
        {#if formError}
          <Alert variant="destructive" role="alert"><AlertDescription>{formError}</AlertDescription></Alert>
        {/if}
        {#each rows as row (row.key)}
          <div class="grid gap-1">
            <div class="flex items-end gap-2">
              <Select label={r.pick} bind:value={row.ingredient} class="min-w-0 flex-1" data-testid="recipe-ingredient">
                <option value="">{r.pick}</option>
                {#each ingredients as i (i.id)}<option value={i.id}>{i.name}</option>{/each}
              </Select>
              <div class="grid w-28 gap-1.5">
                <label class="text-[13px] font-medium" for={`qty-${row.key}`}>{fill(r.qty, { unit: unitOf(row.ingredient) || m.units.g })}</label>
                <Input id={`qty-${row.key}`} inputmode="numeric" autocomplete="off" class="font-mono" bind:value={row.qty} data-testid="recipe-qty" />
              </div>
              <Button type="button" variant="ghost" size="icon" aria-label={r.remove} onclick={() => (rows = rows.filter((x) => x.key !== row.key))}><XIcon class="size-4" /></Button>
            </div>
            {#if rowErrors[row.key]}<p class="text-xs text-destructive-text" role="alert">{rowErrors[row.key]}</p>{/if}
          </div>
        {/each}
        <div><Button type="button" variant="outline" size="sm" onclick={() => (rows = [...rows, blank()])} data-testid="recipe-add-line">{r.addLine}</Button></div>
        {#if preview}
          <p class="text-[13px] text-foreground-2" data-testid="recipe-hpp">
            {fill(r.hppNow, { hpp: formatIDR(preview.hpp) })}{#if !preview.priced}{" · "}{r.hppNoPrice}{/if}
          </p>
        {/if}
        <div class="flex justify-end gap-2">
          <Button type="button" variant="outline" onclick={() => (open = false)}>{messages.common.cancel}</Button>
          <Button type="submit" disabled={busy || loading} data-testid="recipe-submit">{busy ? messages.common.saving : r.save}</Button>
        </div>
      </form>
    {/if}
  </SheetContent>
</Sheet>

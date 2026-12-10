<script lang="ts">
// Add or edit one ingredient. Only a name and a unit are required: price, minimum and opening stock may stay empty,
// so the first ingredient takes one field and one tap. The id is made when the sheet opens and is the
// Idempotency-Key; after a refusal the server keeps (4xx) the next try gets a new id.
import { Field, SegmentedControl } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { Sheet, SheetContent, SheetHeader, SheetTitle } from "@pos/ui/ui/sheet";
import { toast } from "@pos/ui/ui/sonner";
import { messages } from "#lib";
import { refusalKept } from "../api/result.js";
import { fill } from "../catalog/text.js";
import { uuidv7 } from "../ids.js";
import { type Ingredient, type RecipesApi, recipesProblemText, type Unit } from "./api.js";
import { fromCostPerK, parseWhole, toCostPerK } from "./units.js";

type Props = { open: boolean; ingredient: Ingredient | null; api: RecipesApi; onsaved: () => void };
let { open = $bindable(), ingredient, api, onsaved }: Props = $props();

const m = messages.recipes;
const s = m.sheet;

let name = $state("");
let unit = $state<Unit>("g");
let price = $state("");
let min = $state("");
let initial = $state("");
// The price as shown when the sheet opened: an unchanged price is not sent, so a price the field cannot show exactly is kept.
let priceAtOpen = "";
let errors = $state<Record<string, string>>({});
let formError = $state<string | null>(null);
let busy = $state(false);
let id = $state(uuidv7());
let shownFor = $state<string | null>(null);

const editing = $derived(ingredient !== null);
const unitOptions = [
  { value: "g" as const, label: m.units.g },
  { value: "ml" as const, label: m.units.ml },
  { value: "pcs" as const, label: m.units.pcs },
];
const priceUnit = $derived(m.priceUnits[unit]);

$effect(() => {
  if (!open) {
    shownFor = null;
    return;
  }
  const key = ingredient?.id ?? "new";
  if (shownFor === key) return;
  shownFor = key;
  name = ingredient?.name ?? "";
  unit = ingredient?.unit ?? "g";
  const p = ingredient?.cost_per_k == null ? null : fromCostPerK(ingredient.unit, ingredient.cost_per_k);
  price = p === null || p === 0 ? "" : String(p);
  priceAtOpen = price;
  min = ingredient && ingredient.min_qty > 0 ? String(ingredient.min_qty) : "";
  initial = "";
  errors = {};
  formError = null;
  id = uuidv7();
});

function optionalWhole(text: string, field: string, into: Record<string, string>): number | null {
  if (text.trim() === "") return 0;
  const n = parseWhole(text);
  if (n === null) into[field] = s.invalidNumber;
  return n;
}

async function submit(event: SubmitEvent) {
  event.preventDefault();
  if (busy) return;
  formError = null;
  const bad: Record<string, string> = {};
  const trimmed = name.trim();
  if (trimmed === "" || [...trimmed].length > 80) bad.name = s.invalidName;
  const p = optionalWhole(price, "price", bad);
  const mn = optionalWhole(min, "min", bad);
  const ini = editing ? 0 : optionalWhole(initial, "initial", bad);
  errors = bad;
  if (Object.keys(bad).length > 0 || p === null || mn === null || ini === null) return;
  busy = true;
  const result = ingredient
    ? await api.updateIngredient(ingredient.id, {
        name: trimmed,
        min_qty: mn,
        ...(price.trim() !== priceAtOpen ? { cost_per_k: toCostPerK(unit, p) } : {}),
      })
    : await api.createIngredient({
        id,
        name: trimmed,
        unit,
        cost_per_k: toCostPerK(unit, p),
        min_qty: mn,
        initial_qty: ini,
      });
  busy = false;
  if (!result.ok) {
    formError = recipesProblemText(result.problem);
    if (refusalKept(result.problem)) id = uuidv7();
    return;
  }
  toast.success(fill(s.saved, { name: trimmed }));
  open = false;
  onsaved();
}
</script>

<Sheet bind:open>
  <SheetContent side="right" class="overflow-y-auto sm:max-w-md">
    <SheetHeader><SheetTitle>{editing ? s.editTitle : s.addTitle}</SheetTitle></SheetHeader>
    <form class="grid content-start gap-4 px-[22px] pb-[22px]" onsubmit={submit} novalidate data-testid="ingredient-form">
      {#if formError}
        <Alert variant="destructive" role="alert"><AlertDescription>{formError}</AlertDescription></Alert>
      {/if}
      <Field label={s.name} placeholder={s.namePlaceholder} error={errors.name} maxlength={80} autocomplete="off" bind:value={name} data-testid="ingredient-name" />
      {#if !editing}
        <div class="grid gap-1.5">
          <span class="text-[13px] font-medium">{s.unit}</span>
          <SegmentedControl size="compact" label={s.unit} options={unitOptions} value={unit} onchange={(v: Unit) => (unit = v)} testid="ingredient-unit" />
          <p class="text-xs text-muted-foreground">{s.unitHint}</p>
        </div>
      {/if}
      <Field label={fill(s.price, { unit: priceUnit })} hint={s.priceHint} error={errors.price} inputmode="numeric" autocomplete="off" class="[&_input]:font-mono" bind:value={price} data-testid="ingredient-price" />
      <Field label={fill(s.min, { unit: m.units[unit] })} hint={s.minHint} error={errors.min} inputmode="numeric" autocomplete="off" class="[&_input]:font-mono" bind:value={min} data-testid="ingredient-min" />
      {#if !editing}
        <Field label={fill(s.initial, { unit: m.units[unit] })} hint={s.initialHint} error={errors.initial} inputmode="numeric" autocomplete="off" class="[&_input]:font-mono" bind:value={initial} data-testid="ingredient-initial" />
      {/if}
      <div class="flex justify-end gap-2">
        <Button type="button" variant="outline" onclick={() => (open = false)}>{messages.common.cancel}</Button>
        <Button type="submit" disabled={busy} data-testid="ingredient-submit">{busy ? messages.common.saving : s.save}</Button>
      </div>
    </form>
  </SheetContent>
</Sheet>

<script lang="ts">
// Barang masuk, penyesuaian, or physical count of one ingredient. Barang masuk is the default and takes one number.
// The id is made when the sheet opens and is the Idempotency-Key.
import { Field, SegmentedControl } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { Sheet, SheetContent, SheetHeader, SheetTitle } from "@pos/ui/ui/sheet";
import { toast } from "@pos/ui/ui/sonner";
import { messages } from "#lib";
import { refusalKept } from "../api/result.js";
import { fill } from "../catalog/text.js";
import { uuidv7 } from "../ids.js";
import { type Ingredient, type MoveKind, type RecipesApi, recipesProblemText } from "./api.js";
import { formatAmount, parseSigned, parseWhole } from "./units.js";

type Props = { open: boolean; ingredient: Ingredient | null; api: RecipesApi; onsaved: () => void };
let { open = $bindable(), ingredient, api, onsaved }: Props = $props();

const m = messages.recipes;
const s = m.move;

let kind = $state<MoveKind>("receive");
let qty = $state("");
let note = $state("");
let error = $state<string | null>(null);
let formError = $state<string | null>(null);
let busy = $state(false);
let id = $state(uuidv7());
let shownFor = $state<string | null>(null);

const options = [
  { value: "receive" as const, label: s.kinds.receive },
  { value: "adjustment" as const, label: s.kinds.adjustment },
  { value: "count" as const, label: s.kinds.count },
];
const unitName = $derived(ingredient ? m.units[ingredient.unit] : "");
const qtyLabel = $derived(
  fill(kind === "receive" ? s.qtyReceive : kind === "adjustment" ? s.qtyAdjust : s.qtyCount, {
    unit: unitName,
  }),
);

function parsed(): number | null {
  if (kind === "adjustment") return parseSigned(qty);
  const n = parseWhole(qty);
  return kind === "receive" && n === 0 ? null : n;
}

// What the shelf holds after this entry, so a typo shows before it is saved.
const after = $derived.by(() => {
  const n = parsed();
  if (!ingredient || n === null) return null;
  return kind === "count" ? n : ingredient.on_hand + n;
});

$effect(() => {
  if (!open) {
    shownFor = null;
    return;
  }
  const key = ingredient?.id ?? "";
  if (shownFor === key) return;
  shownFor = key;
  kind = "receive";
  qty = "";
  note = "";
  error = null;
  formError = null;
  id = uuidv7();
});

async function submit(event: SubmitEvent) {
  event.preventDefault();
  if (!ingredient || busy) return;
  formError = null;
  const n = parsed();
  if (n === null) {
    error = s.invalid;
    return;
  }
  error = null;
  busy = true;
  const result = await api.record({
    id,
    ingredient_id: ingredient.id,
    kind,
    qty: n,
    ...(note.trim() ? { note: note.trim() } : {}),
  });
  busy = false;
  if (!result.ok) {
    formError = recipesProblemText(result.problem);
    if (refusalKept(result.problem)) id = uuidv7();
    return;
  }
  if (kind === "count" && result.data.qty_delta === 0) toast.info(s.nothing);
  else toast.success(fill(s.saved, { name: ingredient.name }));
  open = false;
  onsaved();
}
</script>

<Sheet bind:open>
  <SheetContent side="right" class="overflow-y-auto sm:max-w-md">
    <SheetHeader><SheetTitle>{ingredient ? fill(s.title, { name: ingredient.name }) : ""}</SheetTitle></SheetHeader>
    {#if ingredient}
      <form class="grid content-start gap-4 px-[22px] pb-[22px]" onsubmit={submit} novalidate data-testid="move-form">
        <p class="text-[13px] text-foreground-2">{fill(s.current, { qty: formatAmount(ingredient.on_hand, ingredient.unit) })}</p>
        {#if formError}
          <Alert variant="destructive" role="alert"><AlertDescription>{formError}</AlertDescription></Alert>
        {/if}
        <div class="grid gap-1.5">
          <span class="text-[13px] font-medium">{s.kind}</span>
          <SegmentedControl size="compact" label={s.kind} {options} value={kind} onchange={(v: MoveKind) => (kind = v)} testid="move-kind" />
        </div>
        <Field label={qtyLabel} error={error ?? undefined} inputmode={kind === "adjustment" ? "text" : "numeric"} autocomplete="off" class="[&_input]:font-mono" bind:value={qty} data-testid="move-qty" />
        <Field label={s.note} placeholder={s.notePlaceholder} maxlength={200} autocomplete="off" bind:value={note} data-testid="move-note" />
        {#if after !== null}
          <p class="text-[13px] text-foreground-2" data-testid="move-after">{fill(s.after, { qty: formatAmount(after, ingredient.unit) })}</p>
        {/if}
        <div class="flex justify-end gap-2">
          <Button type="button" variant="outline" onclick={() => (open = false)}>{messages.common.cancel}</Button>
          <Button type="submit" disabled={busy} data-testid="move-submit">{busy ? messages.common.saving : s.submit}</Button>
        </div>
      </form>
    {/if}
  </SheetContent>
</Sheet>

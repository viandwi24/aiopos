<script lang="ts">
// "Pembelian baru" and "Ubah pembelian" (draft only): supplier, destination outlet, the items found in the stock of
// that outlet (plus ingredients while fnb.recipes is on), a quantity and a unit cost each. Nothing reaches stock until
// goods are received. The id is made here, so pressing save twice, or a retry after a dropped answer, is the same
// order. Totals shown are a preview; the server computes them.
import { Field, formatIDR } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@pos/ui/ui/dialog";
import { Input } from "@pos/ui/ui/input";
import { toast } from "@pos/ui/ui/sonner";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { refusalKept } from "#lib/api/result.js";
import { session } from "#lib/api/session.svelte.js";
import { fill } from "#lib/catalog/text.js";
import { uuidv7 } from "#lib/ids.js";
import { modulesStore } from "#lib/platform/instance.js";
import { activeKeys } from "#lib/platform/summary.js";
import { type Ingredient, RecipesApi } from "#lib/recipes/api.js";
import { businessStore } from "#lib/shell/instance.js";
import { StockApi, type StockLevel } from "#lib/stock/api.js";
import { itemName } from "#lib/stock/levels.js";
import Select from "#lib/ui/select.svelte";
import { type Order, PurchasingApi, purchasingProblemText, type Supplier } from "./api.js";
import { type DraftLine, previewTotal, toRequestLines } from "./format.js";

type Props = {
  open: boolean;
  /** The draft to edit; null starts a new one. */
  order: Order | null;
  suppliers: Supplier[];
  onsaved: (order: Order) => void;
};
let { open = $bindable(false), order, suppliers, onsaved }: Props = $props();

const m = messages.purchasing;
const f = m.form;
const api = new PurchasingApi(makeApiClient(), () => session.businessId);
const stock = new StockApi(makeApiClient(), () => session.businessId);
const recipes = new RecipesApi(makeApiClient(), () => session.businessId);
const outlets = $derived(businessStore.outlets);
const hasRecipes = $derived(new Set(activeKeys(modulesStore.items)).has("fnb.recipes"));
const usable = $derived(suppliers.filter((s) => !s.archived));

let supplier = $state("");
let outlet = $state("");
let expected = $state("");
let note = $state("");
let search = $state("");
let id = $state(uuidv7());
let levels = $state<StockLevel[]>([]);
let levelsFor = "";
let ingredients = $state<Ingredient[]>([]);
let lines = $state<DraftLine[]>([]);
let loadError = $state<string | null>(null);
let error = $state<string | null>(null);
let badLine = $state<number | null>(null);
let saving = $state(false);
let shownFor = $state<string | null>(null);

type Choice = { kind: "variant" | "ingredient"; item_id: string; name: string; unit: string; hint: string };
const choices = $derived.by<Choice[]>(() => {
  const all: Choice[] = levels.map((l) => ({
    kind: "variant",
    item_id: l.variant_id,
    name: itemName(l),
    unit: "",
    hint: l.sku,
  }));
  if (hasRecipes) {
    for (const i of ingredients.filter((x) => !x.archived)) {
      all.push({ kind: "ingredient", item_id: i.id, name: i.name, unit: i.unit, hint: f.kindIngredient });
    }
  }
  return all;
});
const matches = $derived.by(() => {
  const words = search.trim().toLowerCase().split(/\s+/).filter(Boolean);
  const taken = new Set(lines.map((l) => `${l.kind}:${l.item_id}`));
  return choices
    .filter((c) => !taken.has(`${c.kind}:${c.item_id}`))
    .filter((c) => words.every((w) => `${c.name} ${c.hint}`.toLowerCase().includes(w)))
    .slice(0, 8);
});
const total = $derived(lines.reduce((sum, l) => sum + (previewTotal(l.qty, l.cost, l.kind) ?? 0), 0));

// Opening starts a fresh draft (or loads the one being edited); stock of the outlet is read once per outlet chosen.
$effect(() => {
  if (!open) {
    shownFor = null;
    return;
  }
  const key = order?.id ?? "new";
  if (shownFor === key) return;
  shownFor = key;
  supplier = order?.supplier_id ?? usable[0]?.id ?? "";
  outlet = order?.outlet_id ?? outlets[0]?.id ?? "";
  expected = order?.expected_date ?? "";
  note = order?.note ?? "";
  search = "";
  error = null;
  badLine = null;
  lines = (order?.lines ?? []).map((l) => ({
    id: l.id,
    kind: l.kind,
    item_id: l.item_id,
    name: l.name,
    unit: l.unit,
    qty: l.qty.replace(".", ","),
    cost: l.unit_cost === 0 ? "" : String(l.unit_cost),
  }));
  id = uuidv7();
  levelsFor = "";
  if (hasRecipes) {
    void recipes.ingredients().then((r) => {
      if (r.ok) ingredients = r.data.items;
    });
  }
});

$effect(() => {
  if (!open || !outlet || outlet === levelsFor) return;
  levelsFor = outlet;
  loadError = null;
  void stock.allLevels(outlet).then((r) => {
    if (levelsFor !== outlet) return;
    if (r.ok) levels = r.data.items;
    else {
      levels = [];
      loadError = f.loadFailed;
    }
  });
});

function add(c: Choice) {
  lines = [...lines, { kind: c.kind, item_id: c.item_id, name: c.name, unit: c.unit, qty: "1", cost: "" }];
  search = "";
}

async function save() {
  if (saving) return;
  error = null;
  badLine = null;
  if (!supplier) {
    error = f.needSupplier;
    return;
  }
  if (!outlet) {
    error = f.needOutlet;
    return;
  }
  const r = toRequestLines(lines);
  if (!r.ok) {
    error = r.reason === "qty" ? f.badQty : f.badCost;
    badLine = r.index;
    return;
  }
  saving = true;
  const body = {
    supplier_id: supplier,
    outlet_id: outlet,
    expected_date: expected === "" ? null : expected,
    note: note.trim(),
    lines: r.lines,
  };
  const result = order ? await api.setOrder(order.id, body) : await api.createOrder(id, body);
  saving = false;
  if (result.ok) {
    open = false;
    toast.success(fill(f.saved, { number: result.data.number }));
    onsaved(result.data);
    return;
  }
  error = purchasingProblemText(result.problem);
  if (refusalKept(result.problem)) id = uuidv7();
}
</script>

<Dialog bind:open>
  <DialogContent class="max-h-[90vh] overflow-y-auto sm:max-w-2xl">
    <DialogHeader>
      <DialogTitle>{order ? f.editTitle : f.createTitle}</DialogTitle>
      <DialogDescription>{f.lead}</DialogDescription>
    </DialogHeader>
    <form
      class="grid gap-4"
      onsubmit={(e) => {
        e.preventDefault();
        void save();
      }}
      novalidate
      data-testid="order-form"
    >
      {#if error}<Alert variant="destructive" role="alert"><AlertDescription>{error}</AlertDescription></Alert>{/if}
      <div class="grid gap-3 sm:grid-cols-2">
        <Select label={f.supplier} bind:value={supplier} data-testid="order-supplier">
          {#each usable as s (s.id)}<option value={s.id}>{s.name}</option>{/each}
        </Select>
        <Select label={f.outlet} bind:value={outlet} data-testid="order-outlet">
          {#each outlets as o (o.id)}<option value={o.id}>{o.name}</option>{/each}
        </Select>
        <Field label={f.expected} type="date" bind:value={expected} />
        <Field label={f.note} placeholder={f.notePlaceholder} maxlength={200} autocomplete="off" bind:value={note} />
      </div>

      <div class="grid gap-2">
        <Field label={f.search} hint={f.searchHint} autocomplete="off" bind:value={search} data-testid="order-search" />
        {#if loadError}
          <p class="text-[13px] text-destructive-text" role="alert">{loadError}</p>
        {:else if choices.length === 0}
          <p class="text-[13px] text-muted-foreground">{f.noItems}</p>
        {:else if search.trim() !== "" && matches.length === 0}
          <p class="text-[13px] text-muted-foreground">{f.noMatches}</p>
        {:else if search.trim() !== ""}
          <ul class="grid divide-y divide-border-2 rounded-lg border border-border">
            {#each matches as c (`${c.kind}:${c.item_id}`)}
              <li class="flex items-center justify-between gap-3 px-3 py-2">
                <span class="grid min-w-0">
                  <span class="truncate text-[14px]">{c.name}</span>
                  <span class="text-xs text-muted-foreground">{c.hint}</span>
                </span>
                <Button type="button" size="sm" variant="outline" onclick={() => add(c)}>{f.add}</Button>
              </li>
            {/each}
          </ul>
        {/if}
      </div>

      <div class="grid gap-2">
        <h3 class="text-[13px] font-medium">{f.lines}</h3>
        {#if lines.length === 0}
          <p class="text-[13px] text-muted-foreground">{f.noLines}</p>
        {:else}
          <ul class="grid divide-y divide-border-2 rounded-lg border border-border">
            {#each lines as line, i (`${line.kind}:${line.item_id}`)}
              {@const sub = previewTotal(line.qty, line.cost, line.kind)}
              <li class="grid gap-2 px-3 py-2 sm:grid-cols-[1fr_auto] sm:items-center">
                <span class="grid min-w-0">
                  <span class="truncate text-[14px]">{line.name}{line.unit ? ` (${line.unit})` : ""}</span>
                  <span class="num text-xs text-muted-foreground">{f.lineTotal}: {sub === null ? "–" : formatIDR(sub)}</span>
                </span>
                <span class="flex items-center gap-2">
                  <Input
                    class="num w-20 text-end"
                    inputmode="decimal"
                    aria-label={fill(`${f.qty} {name}`, { name: line.name })}
                    aria-invalid={badLine === i ? true : undefined}
                    bind:value={lines[i]!.qty}
                  />
                  <Input
                    class="num w-28 text-end"
                    inputmode="numeric"
                    placeholder={f.cost}
                    aria-label={fill(`${f.cost} {name}`, { name: line.name })}
                    aria-invalid={badLine === i ? true : undefined}
                    bind:value={lines[i]!.cost}
                  />
                  <Button type="button" size="sm" variant="ghost" onclick={() => (lines = lines.filter((_, j) => j !== i))}>{f.remove}</Button>
                </span>
              </li>
            {/each}
          </ul>
          <p class="text-end text-[14px] font-medium">{f.total}: <span class="num" data-testid="order-total">{formatIDR(total)}</span></p>
        {/if}
      </div>

      <DialogFooter>
        <Button type="button" variant="outline" onclick={() => (open = false)}>{messages.common.cancel}</Button>
        <Button type="submit" disabled={saving} data-testid="order-save">{saving ? f.saving : f.save}</Button>
      </DialogFooter>
    </form>
  </DialogContent>
</Dialog>

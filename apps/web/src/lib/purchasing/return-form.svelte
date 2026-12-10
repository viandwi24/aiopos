<script lang="ts">
// "Retur baru" and "Ubah retur" (draft only): supplier, the outlet the goods leave, the items found in that outlet's
// stock with what is on hand, a quantity and an optional unit cost each (empty = the last purchase price from this
// supplier, set by the server). Nothing reaches stock or debt until the return is sent. The id is made here, so
// pressing save twice, or a retry after a dropped answer, is the same return. Totals shown are a preview.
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
import { businessStore } from "#lib/shell/instance.js";
import { StockApi, type StockLevel } from "#lib/stock/api.js";
import { itemName } from "#lib/stock/levels.js";
import { formatQty, parseQty } from "#lib/stock/qty.js";
import Select from "#lib/ui/select.svelte";
import { PurchasingApi, purchasingProblemText, type Return, type Supplier } from "./api.js";
import { lineTotal, MAX_QTY_MILLI, milliText, parseRupiah } from "./format.js";

type Props = {
  open: boolean;
  /** The draft to edit; null starts a new one. */
  draft: Return | null;
  suppliers: Supplier[];
  onsaved: (r: Return) => void;
};
let { open = $bindable(false), draft, suppliers, onsaved }: Props = $props();

const m = messages.purchasing;
const f = m.returns.form;
const api = new PurchasingApi(makeApiClient(), () => session.businessId);
const stock = new StockApi(makeApiClient(), () => session.businessId);
const outlets = $derived(businessStore.outlets);

type Row = { id?: string; variant_id: string; name: string; qty: string; cost: string };

let supplier = $state("");
let outlet = $state("");
let note = $state("");
let search = $state("");
let id = $state(uuidv7());
let levels = $state<StockLevel[]>([]);
let levelsFor = "";
let rows = $state<Row[]>([]);
let loadError = $state<string | null>(null);
let error = $state<string | null>(null);
let badLine = $state<number | null>(null);
let saving = $state(false);
let shownFor = $state<string | null>(null);

const onHand = $derived(new Map(levels.map((l) => [l.variant_id, l.on_hand])));
const matches = $derived.by(() => {
  const words = search.trim().toLowerCase().split(/\s+/).filter(Boolean);
  const taken = new Set(rows.map((r) => r.variant_id));
  return levels
    .filter((l) => !taken.has(l.variant_id))
    .filter((l) => words.every((w) => `${itemName(l)} ${l.sku}`.toLowerCase().includes(w)))
    .slice(0, 8);
});

function preview(r: Row): number | null {
  const q = parseQty(r.qty);
  if (!q.ok || q.milli <= 0 || q.milli > MAX_QTY_MILLI) return null;
  const cost = r.cost.trim() === "" ? null : parseRupiah(r.cost);
  return cost === null ? null : lineTotal(cost, q.milli);
}
const total = $derived(rows.reduce((sum, r) => sum + (preview(r) ?? 0), 0));

$effect(() => {
  if (!open) {
    shownFor = null;
    return;
  }
  const key = draft?.id ?? "new";
  if (shownFor === key) return;
  shownFor = key;
  supplier = draft?.supplier_id ?? suppliers.find((s) => !s.archived)?.id ?? "";
  outlet = draft?.outlet_id ?? outlets[0]?.id ?? "";
  note = draft?.note ?? "";
  search = "";
  error = null;
  badLine = null;
  rows = (draft?.lines ?? []).map((l) => ({
    id: l.id,
    variant_id: l.variant_id,
    name: l.name,
    qty: l.qty.replace(".", ","),
    cost: String(l.unit_cost),
  }));
  id = uuidv7();
  levelsFor = "";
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

function add(l: StockLevel) {
  rows = [...rows, { variant_id: l.variant_id, name: itemName(l), qty: "1", cost: "" }];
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
  const lines: { id?: string; variant_id: string; qty: string; unit_cost?: number | null }[] = [];
  for (const [i, r] of rows.entries()) {
    const q = parseQty(r.qty);
    const have = parseQty(onHand.get(r.variant_id) ?? "0");
    if (
      !q.ok ||
      q.milli <= 0 ||
      q.milli > MAX_QTY_MILLI ||
      (have.ok && levels.length > 0 && q.milli > have.milli)
    ) {
      error = f.badQty;
      badLine = i;
      return;
    }
    const cost = r.cost.trim() === "" ? null : parseRupiah(r.cost);
    if (r.cost.trim() !== "" && cost === null) {
      error = f.badCost;
      badLine = i;
      return;
    }
    lines.push({
      ...(r.id ? { id: r.id } : {}),
      variant_id: r.variant_id,
      qty: milliText(q.milli),
      unit_cost: cost,
    });
  }
  saving = true;
  const body = { supplier_id: supplier, outlet_id: outlet, note: note.trim(), lines };
  const result = draft ? await api.setReturn(draft.id, body) : await api.createReturn(id, body);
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
      <DialogTitle>{draft ? f.editTitle : f.createTitle}</DialogTitle>
      <DialogDescription>{f.lead}</DialogDescription>
    </DialogHeader>
    <form
      class="grid gap-4"
      onsubmit={(e) => {
        e.preventDefault();
        void save();
      }}
      novalidate
      data-testid="return-form"
    >
      {#if error}<Alert variant="destructive" role="alert"><AlertDescription>{error}</AlertDescription></Alert>{/if}
      <div class="grid gap-3 sm:grid-cols-2">
        <Select label={f.supplier} bind:value={supplier} data-testid="return-supplier">
          {#each suppliers.filter((s) => !s.archived || s.id === draft?.supplier_id) as s (s.id)}<option value={s.id}>{s.name}</option>{/each}
        </Select>
        <Select label={f.outlet} bind:value={outlet} data-testid="return-outlet">
          {#each outlets as o (o.id)}<option value={o.id}>{o.name}</option>{/each}
        </Select>
        <Field class="sm:col-span-2" label={f.note} placeholder={f.notePlaceholder} maxlength={200} autocomplete="off" bind:value={note} />
      </div>

      <div class="grid gap-2">
        <Field label={f.search} hint={f.searchHint} autocomplete="off" bind:value={search} data-testid="return-search" />
        {#if loadError}
          <p class="text-[13px] text-destructive-text" role="alert">{loadError}</p>
        {:else if levels.length === 0}
          <p class="text-[13px] text-muted-foreground">{f.noItems}</p>
        {:else if search.trim() !== "" && matches.length === 0}
          <p class="text-[13px] text-muted-foreground">{f.noMatches}</p>
        {:else if search.trim() !== ""}
          <ul class="grid divide-y divide-border-2 rounded-lg border border-border">
            {#each matches as l (l.variant_id)}
              <li class="flex items-center justify-between gap-3 px-3 py-2">
                <span class="grid min-w-0">
                  <span class="truncate text-[14px]">{itemName(l)}</span>
                  <span class="num text-xs text-muted-foreground">{l.sku} · {fill(f.onHand, { qty: formatQty(l.on_hand) })}</span>
                </span>
                <Button type="button" size="sm" variant="outline" onclick={() => add(l)}>{f.add}</Button>
              </li>
            {/each}
          </ul>
        {/if}
      </div>

      <div class="grid gap-2">
        <h3 class="text-[13px] font-medium">{f.lines}</h3>
        {#if rows.length === 0}
          <p class="text-[13px] text-muted-foreground">{f.noLines}</p>
        {:else}
          <ul class="grid divide-y divide-border-2 rounded-lg border border-border">
            {#each rows as row, i (row.variant_id)}
              {@const sub = preview(row)}
              <li class="grid gap-2 px-3 py-2 sm:grid-cols-[1fr_auto] sm:items-center">
                <span class="grid min-w-0">
                  <span class="truncate text-[14px]">{row.name}</span>
                  <span class="num text-xs text-muted-foreground">
                    {#if onHand.has(row.variant_id)}{fill(f.onHand, { qty: formatQty(onHand.get(row.variant_id) ?? "0") })} · {/if}{f.lineTotal}: {sub === null ? "–" : formatIDR(sub)}
                  </span>
                </span>
                <span class="flex items-center gap-2">
                  <Input
                    class="num w-20 text-end"
                    inputmode="decimal"
                    aria-label={`${f.qty} ${row.name}`}
                    aria-invalid={badLine === i ? true : undefined}
                    bind:value={rows[i]!.qty}
                  />
                  <Input
                    class="num w-28 text-end"
                    inputmode="numeric"
                    placeholder={f.cost}
                    aria-label={`${f.cost} ${row.name}`}
                    aria-invalid={badLine === i ? true : undefined}
                    bind:value={rows[i]!.cost}
                  />
                  <Button type="button" size="sm" variant="ghost" onclick={() => (rows = rows.filter((_, j) => j !== i))}>{f.remove}</Button>
                </span>
              </li>
            {/each}
          </ul>
          <p class="text-xs text-muted-foreground">{f.costHint}</p>
          <p class="text-end text-[14px] font-medium">{f.total}: <span class="num" data-testid="return-total">{formatIDR(total)}</span></p>
        {/if}
      </div>

      <DialogFooter>
        <Button type="button" variant="outline" onclick={() => (open = false)}>{messages.common.cancel}</Button>
        <Button type="submit" disabled={saving} data-testid="return-save">{saving ? f.saving : f.save}</Button>
      </DialogFooter>
    </form>
  </DialogContent>
</Dialog>

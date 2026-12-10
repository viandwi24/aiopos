<script lang="ts">
// "Terima barang": what arrived now (a part or all), with the price actually paid. Quantities start empty, so a
// partial delivery is just the lines that came. One tap on "Semua sisa" fills the rest of every line. The receipt id
// is made when the dialog opens and is the Idempotency-Key. Stock, the bill and the event are the server's, in one go.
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
import { refusalKept } from "#lib/api/result.js";
import { fill } from "#lib/catalog/text.js";
import { uuidv7 } from "#lib/ids.js";
import { formatQty } from "#lib/stock/qty.js";
import { isDay } from "#lib/time.js";
import { type CostMethod, type Order, type PurchasingApi, purchasingProblemText } from "./api.js";
import { milliText, parseQuantity, parseRupiah, previewTotal, remainingMilli } from "./format.js";

type Props = {
  open: boolean;
  order: Order | null;
  termDays: number;
  api: PurchasingApi;
  onsaved: (order: Order) => void;
};
let { open = $bindable(false), order, termDays, api, onsaved }: Props = $props();

const m = messages.purchasing;
const r = m.receive;

let qty = $state<Record<string, string>>({});
let cost = $state<Record<string, string>>({});
let dueDate = $state("");
let note = $state("");
let updateCost = $state(false);
// The cost method of the business (PAR-13): with "average" the server updates the cost by itself, so the box is hidden.
let costMethod = $state<CostMethod>("last");
let id = $state(uuidv7());
let error = $state<string | null>(null);
let badLine = $state<string | null>(null);
let saving = $state(false);
let shownFor = $state<string | null>(null);

const open_ = $derived((order?.lines ?? []).filter((l) => remainingMilli(l.qty, l.received) > 0));
const total = $derived(
  open_.reduce(
    (sum, l) =>
      sum +
      ((qty[l.id] ?? "").trim() === "" ? 0 : (previewTotal(qty[l.id] ?? "", cost[l.id] ?? "", l.kind) ?? 0)),
    0,
  ),
);

$effect(() => {
  if (!open) {
    shownFor = null;
    return;
  }
  const key = order?.id ?? "";
  if (shownFor === key) return;
  shownFor = key;
  qty = {};
  cost = Object.fromEntries(
    (order?.lines ?? []).map((l) => [l.id, l.unit_cost === 0 ? "" : String(l.unit_cost)]),
  );
  dueDate = "";
  note = "";
  updateCost = false;
  error = null;
  badLine = null;
  id = uuidv7();
  void api.settings().then((res) => {
    if (res.ok) costMethod = res.data.cost_method;
  });
});

function fillAll() {
  qty = Object.fromEntries(open_.map((l) => [l.id, milliText(remainingMilli(l.qty, l.received))]));
}

async function save() {
  if (saving || !order) return;
  error = null;
  badLine = null;
  const lines: { order_line_id: string; qty: string; unit_cost?: number }[] = [];
  for (const l of open_) {
    const text = (qty[l.id] ?? "").trim();
    if (text === "") continue;
    const q = parseQuantity(text, l.kind);
    if (q === null || q > remainingMilli(l.qty, l.received)) {
      error = r.badQty;
      badLine = l.id;
      return;
    }
    const c = (cost[l.id] ?? "").trim() === "" ? 0 : parseRupiah(cost[l.id] ?? "");
    if (c === null) {
      error = r.badCost;
      badLine = l.id;
      return;
    }
    lines.push({ order_line_id: l.id, qty: milliText(q), unit_cost: c });
  }
  if (lines.length === 0) {
    error = r.needLines;
    return;
  }
  if (dueDate !== "" && !isDay(dueDate)) {
    error = r.badDate;
    return;
  }
  saving = true;
  const result = await api.receive(order.id, {
    receipt_id: id,
    lines,
    ...(dueDate !== "" ? { due_date: dueDate } : {}),
    ...(updateCost && costMethod !== "average" ? { update_cost: true } : {}),
    ...(note.trim() !== "" ? { note: note.trim() } : {}),
  });
  saving = false;
  if (result.ok) {
    const number = result.data.receipts?.at(-1)?.number ?? "";
    open = false;
    toast.success(fill(r.saved, { number }));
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
      <DialogTitle>{r.title}{order ? ` ${order.number}` : ""}</DialogTitle>
      <DialogDescription>{r.lead}</DialogDescription>
    </DialogHeader>
    <form
      class="grid gap-4"
      onsubmit={(e) => {
        e.preventDefault();
        void save();
      }}
      novalidate
      data-testid="receive-form"
    >
      {#if error}<Alert variant="destructive" role="alert"><AlertDescription>{error}</AlertDescription></Alert>{/if}
      <div class="flex justify-end"><Button type="button" size="sm" variant="outline" onclick={fillAll}>Semua sisa</Button></div>
      <ul class="grid divide-y divide-border-2 rounded-lg border border-border">
        {#each open_ as l (l.id)}
          {@const left = remainingMilli(l.qty, l.received)}
          <li class="grid gap-2 px-3 py-2 sm:grid-cols-[1fr_auto] sm:items-center">
            <span class="grid min-w-0">
              <span class="truncate text-[14px]">{l.name}</span>
              <span class="num text-xs text-muted-foreground">{fill(r.left, { qty: `${formatQty(left)}${l.unit ? ` ${l.unit}` : ""}` })}</span>
            </span>
            <span class="flex items-center gap-2">
              <Input
                class="num w-24 text-end"
                inputmode="decimal"
                placeholder={r.qty}
                aria-label={`${r.qty} ${l.name}`}
                aria-invalid={badLine === l.id ? true : undefined}
                bind:value={qty[l.id]}
                data-testid={`receive-qty-${l.id}`}
              />
              <Input
                class="num w-28 text-end"
                inputmode="numeric"
                placeholder={r.cost}
                aria-label={`${r.cost} ${l.name}`}
                aria-invalid={badLine === l.id ? true : undefined}
                bind:value={cost[l.id]}
              />
            </span>
          </li>
        {/each}
      </ul>
      <p class="text-end text-[14px] font-medium">{r.total}: <span class="num" data-testid="receive-total">{formatIDR(total)}</span></p>
      <div class="grid gap-3 sm:grid-cols-2">
        <Field label={r.dueDate} hint={fill(r.dueHint, { days: String(termDays) })} type="date" bind:value={dueDate} />
        <Field label={r.note} maxlength={200} autocomplete="off" bind:value={note} />
      </div>
      {#if costMethod === "average"}
        <p class="text-xs text-muted-foreground" data-testid="receive-average-note">{m.settings.averageNote}</p>
      {:else}
        <label class="flex items-start gap-2 text-[13px]">
          <input type="checkbox" class="mt-0.5" bind:checked={updateCost} data-testid="receive-update-cost" />
          <span class="grid"><span>{r.updateCost}</span><span class="text-xs text-muted-foreground">{r.updateCostHint}</span></span>
        </label>
      {/if}
      <DialogFooter>
        <Button type="button" variant="outline" onclick={() => (open = false)}>{messages.common.cancel}</Button>
        <Button type="submit" disabled={saving} data-testid="receive-save">{saving ? r.saving : r.save}</Button>
      </DialogFooter>
    </form>
  </DialogContent>
</Dialog>

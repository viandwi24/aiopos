<script lang="ts">
// "Transfer baru" (PKG-01): from and to outlet, the items found in the source outlet's stock and a quantity each.
// The server writes nothing to stock until the draft is sent. The ids are made here, so pressing save twice, or a
// retry after a dropped answer, is the same transfer.
import { Field } from "@pos/ui";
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
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { refusalKept } from "#lib/api/result.js";
import { session } from "#lib/api/session.svelte.js";
import { fill } from "#lib/catalog/text.js";
import { uuidv7 } from "#lib/ids.js";
import { businessStore } from "#lib/shell/instance.js";
import { StockApi, type StockLevel, type StockTransfer } from "#lib/stock/api.js";
import { itemName } from "#lib/stock/levels.js";
import { formatQty } from "#lib/stock/qty.js";
import { type DraftLine, toRequestLines, transferProblemText } from "#lib/stock/transfers.js";
import Select from "#lib/ui/select.svelte";

let { open = $bindable(false), oncreated }: { open?: boolean; oncreated: (transfer: StockTransfer) => void } =
  $props();

const m = messages.stock.transfers;
const f = m.form;
const api = new StockApi(makeApiClient(), () => session.businessId);
const outlets = $derived(businessStore.outlets);

let from = $state("");
let to = $state("");
let note = $state("");
let search = $state("");
let id = $state(uuidv7());
let levels = $state<StockLevel[]>([]);
let levelsFor = "";
let lines = $state<DraftLine[]>([]);
let loadError = $state<string | null>(null);
let error = $state<string | null>(null);
let badVariant = $state<string | null>(null);
let saving = $state(false);

const names = $derived(new Map(levels.map((l) => [l.variant_id, l])));
const matches = $derived.by(() => {
  const words = search.trim().toLowerCase().split(/\s+/).filter(Boolean);
  const taken = new Set(lines.map((l) => l.variant_id));
  return levels
    .filter((l) => !taken.has(l.variant_id))
    .filter((l) => words.every((w) => `${itemName(l)} ${l.sku}`.toLowerCase().includes(w)))
    .slice(0, 8);
});

// Opening starts a fresh draft; the stock of the source outlet is read once per outlet chosen.
$effect(() => {
  if (!open) return;
  from = outlets[0]?.id ?? "";
  to = outlets[1]?.id ?? "";
  note = "";
  search = "";
  lines = [];
  error = null;
  badVariant = null;
  id = uuidv7();
});

$effect(() => {
  if (!open || !from || from === levelsFor) return;
  levelsFor = from;
  loadError = null;
  void api.allLevels(from).then((r) => {
    if (levelsFor !== from) return;
    if (r.ok) levels = r.data.items;
    else {
      levels = [];
      loadError = f.loadFailed;
    }
  });
});

$effect(() => {
  // Another source outlet: items of the old one do not apply.
  void from;
  lines = [];
});

function add(l: StockLevel) {
  lines = [...lines, { variant_id: l.variant_id, qty: "1" }];
  search = "";
}

async function save() {
  if (saving) return;
  error = null;
  badVariant = null;
  if (from === to) {
    error = f.sameOutlet;
    return;
  }
  const r = toRequestLines(lines);
  if (!r.ok) {
    error = r.reason === "empty" ? f.needLines : f.badQty;
    badVariant = r.variantId ?? null;
    return;
  }
  saving = true;
  const trimmed = note.trim();
  const result = await api.createTransfer({
    id,
    from_outlet_id: from,
    to_outlet_id: to,
    ...(trimmed ? { note: trimmed } : {}),
    lines: r.lines,
  });
  saving = false;
  if (result.ok) {
    open = false;
    oncreated(result.data);
    return;
  }
  error = transferProblemText(result.problem, m.errors);
  if (refusalKept(result.problem)) id = uuidv7();
}
</script>

<Dialog bind:open>
  <DialogContent class="max-h-[90vh] overflow-y-auto sm:max-w-xl">
    <DialogHeader>
      <DialogTitle>{f.title}</DialogTitle>
      <DialogDescription>{f.description}</DialogDescription>
    </DialogHeader>
    <form
      class="grid gap-4"
      onsubmit={(e) => {
        e.preventDefault();
        void save();
      }}
      novalidate
    >
      {#if error}<Alert variant="destructive" role="alert"><AlertDescription>{error}</AlertDescription></Alert>{/if}
      <div class="grid gap-3 sm:grid-cols-2">
        <Select label={f.from} bind:value={from} data-testid="transfer-from">
          {#each outlets as o (o.id)}<option value={o.id}>{o.name}</option>{/each}
        </Select>
        <Select label={f.to} bind:value={to} data-testid="transfer-to">
          {#each outlets as o (o.id)}<option value={o.id} disabled={o.id === from}>{o.name}</option>{/each}
        </Select>
      </div>
      <Field label={f.note} placeholder={f.notePlaceholder} maxlength={200} autocomplete="off" bind:value={note} />

      <div class="grid gap-2">
        <Field label={f.search} autocomplete="off" bind:value={search} data-testid="transfer-search" />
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
                  <span class="num text-xs text-muted-foreground">{f.onHand}: {formatQty(l.on_hand)}</span>
                </span>
                <Button type="button" size="sm" variant="outline" onclick={() => add(l)}>{f.add}</Button>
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
            {#each lines as line, i (line.variant_id)}
              {@const level = names.get(line.variant_id)}
              <li class="flex items-center justify-between gap-3 px-3 py-2">
                <span class="grid min-w-0">
                  <span class="truncate text-[14px]">{level ? itemName(level) : line.variant_id}</span>
                  {#if level}<span class="num text-xs text-muted-foreground">{f.onHand}: {formatQty(level.on_hand)}</span>{/if}
                </span>
                <span class="flex items-center gap-2">
                  <Input
                    class="num w-24 text-end"
                    inputmode="decimal"
                    aria-label={fill(f.qtyOf, { name: level ? itemName(level) : "" })}
                    aria-invalid={badVariant === line.variant_id ? true : undefined}
                    bind:value={lines[i]!.qty}
                  />
                  <Button type="button" size="sm" variant="ghost" onclick={() => (lines = lines.filter((_, j) => j !== i))}>{f.remove}</Button>
                </span>
              </li>
            {/each}
          </ul>
        {/if}
      </div>

      <DialogFooter>
        <Button type="button" variant="outline" onclick={() => (open = false)}>{messages.common.cancel}</Button>
        <Button type="submit" disabled={saving} data-testid="transfer-save">{saving ? f.saving : f.save}</Button>
      </DialogFooter>
    </form>
  </DialogContent>
</Dialog>

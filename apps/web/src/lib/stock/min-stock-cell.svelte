<script lang="ts">
// The minimum of one variant, edited in its row (CORE-28 rule 4): Enter or leaving the field saves, Escape puts
// the saved value back, empty clears it. The minimum holds for the variant at every outlet.
import { toast } from "@pos/ui/ui/sonner";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import type { StockApi, StockLevel } from "./api.js";
import { itemName, parseMinStock } from "./levels.js";
import { stockProblemText } from "./movements.js";
import { formatQty, fromApi, inputText } from "./qty.js";

type Props = {
  level: StockLevel;
  api: StockApi;
  canWrite: boolean;
  onsaved: (variantId: string, minStock: string | null) => void;
};

let { level, api, canWrite, onsaved }: Props = $props();
const l = messages.stock.levels;

let text = $state("");
let editing = $state(false);
let busy = $state(false);
let error = $state<string | null>(null);

$effect(() => {
  if (!editing) text = inputText(level.min_stock);
});

async function save() {
  const parsed = parseMinStock(text);
  if (!parsed.ok) {
    error = l.minInvalid;
    return;
  }
  error = null;
  if (fromApi(parsed.value) === fromApi(level.min_stock)) {
    editing = false;
    return;
  }
  busy = true;
  const result = await api.setMinStock(level.variant_id, parsed.value);
  busy = false;
  if (!result.ok) {
    error = stockProblemText(result.problem);
    editing = false;
    return;
  }
  const name = itemName(level);
  toast.success(fill(result.data.min_stock === null ? l.minCleared : l.minSaved, { name }));
  onsaved(level.variant_id, result.data.min_stock ?? null);
  editing = false;
}

function onkeydown(event: KeyboardEvent & { currentTarget: HTMLInputElement }) {
  if (event.key === "Enter") {
    event.preventDefault();
    event.currentTarget.blur();
  } else if (event.key === "Escape") {
    editing = false;
    error = null;
    text = inputText(level.min_stock);
    event.currentTarget.blur();
  }
}
</script>

{#if canWrite}
  <div class="grid justify-items-end gap-0.5">
    <input
      class="h-8 w-20 rounded-md border border-transparent bg-transparent px-2 text-end font-mono text-[13px] tabular-nums hover:border-input focus-visible:border-ring focus-visible:bg-card focus-visible:shadow-ring focus-visible:outline-none aria-invalid:border-destructive"
      inputmode="decimal"
      autocomplete="off"
      placeholder={l.minPlaceholder}
      aria-label={fill(l.minLabel, { name: itemName(level) })}
      aria-invalid={error ? true : undefined}
      title={error ?? l.minHint}
      disabled={busy}
      bind:value={text}
      oninput={() => (editing = true)}
      onblur={() => editing && save()}
      {onkeydown}
      data-testid="min-stock-input"
    />
    {#if error}<span class="max-w-40 text-end text-xs text-destructive-text" role="alert">{error}</span>{/if}
  </div>
{:else}
  <span class="num text-[13px] text-foreground-2">{level.min_stock === null ? "–" : formatQty(level.min_stock)}</span>
{/if}

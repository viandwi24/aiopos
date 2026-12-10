<script lang="ts">
// The adjustment form (CORE-29 rule 1) for one variant at one outlet. The id is made when the sheet opens and is
// the Idempotency-Key, so a retry after a dropped answer never writes a second movement; after a refusal the
// server keeps (4xx), the next try gets a new id, because the body has changed.
import { Field, SegmentedControl } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@pos/ui/ui/sheet";
import { toast } from "@pos/ui/ui/sonner";
import { messages } from "#lib";
import { refusalKept } from "../api/result.js";
import { fill } from "../catalog/text.js";
import { uuidv7 } from "../ids.js";
import Select from "../ui/select.svelte";
import {
  type AdjustErrors,
  adjustBody,
  balanceAfter,
  type Direction,
  defaultReason,
  NOTE_MAX,
  reasonsFor,
} from "./adjust.js";
import type { StockAdjustReason, StockApi, StockLevel, StockMovement } from "./api.js";
import { itemName } from "./levels.js";
import { stockProblemText } from "./movements.js";
import { formatQty } from "./qty.js";

type Props = {
  open: boolean;
  level: StockLevel | null;
  api: StockApi;
  onsaved: (movement: StockMovement) => void;
};

let { open = $bindable(), level, api, onsaved }: Props = $props();

const m = messages.stock;
const a = m.adjust;

let direction = $state<Direction>("in");
let qty = $state("");
let reason = $state<StockAdjustReason>("received");
let note = $state("");
let errors = $state<AdjustErrors>({});
let formError = $state<string | null>(null);
let busy = $state(false);
let id = $state(uuidv7());
let shownFor = $state<string | null>(null);

// A fresh form each time the sheet opens for a row.
$effect(() => {
  if (!open || !level) return;
  const key = `${level.variant_id}:${level.outlet_id}`;
  if (shownFor === key) return;
  shownFor = key;
  direction = "in";
  qty = "";
  reason = "received";
  note = "";
  errors = {};
  formError = null;
  id = uuidv7();
});

$effect(() => {
  if (!open) shownFor = null;
});

const after = $derived(level ? balanceAfter(level.on_hand, { direction, qty }) : null);
const options = $derived([
  { value: "in" as const, label: a.add },
  { value: "out" as const, label: a.remove },
]);

function pickDirection(next: Direction) {
  direction = next;
  reason = defaultReason(next, reason);
}

async function submit(event: SubmitEvent) {
  event.preventDefault();
  if (!level || busy) return;
  formError = null;
  const built = adjustBody(
    { direction, qty, reason, note },
    { id, outlet_id: level.outlet_id, variant_id: level.variant_id },
  );
  if (!built.ok) {
    errors = built.errors;
    return;
  }
  errors = {};
  busy = true;
  const result = await api.adjust(built.body);
  busy = false;
  if (!result.ok) {
    formError = stockProblemText(result.problem);
    if (refusalKept(result.problem)) id = uuidv7();
    return;
  }
  toast.success(fill(a.saved, { name: itemName(level) }));
  open = false;
  onsaved(result.data);
}
</script>

<Sheet bind:open>
  <SheetContent side="right" class="overflow-y-auto sm:max-w-md">
    <SheetHeader>
      <SheetTitle>{a.title}</SheetTitle>
      <SheetDescription>{a.description}</SheetDescription>
    </SheetHeader>

    {#if level}
      <form class="grid content-start gap-4 px-[22px] pb-[22px]" onsubmit={submit} novalidate data-testid="adjust-form">
        <div class="grid gap-0.5 rounded-lg border border-border bg-muted px-3 py-2.5">
          <p class="text-[14px] font-medium">{itemName(level)}</p>
          <p class="text-[13px] text-muted-foreground">
            {level.outlet_name}{#if level.sku}{" · "}<span class="font-mono">{level.sku}</span>{/if}
          </p>
          <p class="text-[13px] text-foreground-2">{fill(a.current, { qty: formatQty(level.on_hand) })}</p>
        </div>

        {#if formError}
          <Alert variant="destructive" role="alert"><AlertDescription>{formError}</AlertDescription></Alert>
        {/if}

        <div class="grid gap-1.5">
          <span class="text-[13px] font-medium">{a.direction}</span>
          <SegmentedControl size="compact" label={a.direction} {options} value={direction} onchange={pickDirection} testid="adjust-direction" />
        </div>

        <Field
          label={a.qty}
          hint={a.qtyHint}
          error={errors.qty}
          inputmode="decimal"
          autocomplete="off"
          class="[&_input]:font-mono"
          bind:value={qty}
          data-testid="adjust-qty"
        />

        <Select label={a.reason} error={errors.reason} bind:value={reason} data-testid="adjust-reason">
          {#each reasonsFor(direction) as r (r)}<option value={r}>{m.adjustReasons[r]}</option>{/each}
        </Select>

        <Field
          label={a.note}
          placeholder={a.notePlaceholder}
          error={errors.note}
          maxlength={NOTE_MAX}
          autocomplete="off"
          bind:value={note}
          data-testid="adjust-note"
        />

        {#if after !== null}
          <p class="text-[13px] text-foreground-2" data-testid="adjust-after">
            {fill(a.after, { qty: formatQty(after) })}
          </p>
        {/if}

        <div class="flex justify-end gap-2">
          <Button type="button" variant="outline" onclick={() => (open = false)}>{messages.common.cancel}</Button>
          <Button type="submit" disabled={busy} data-testid="adjust-submit">{busy ? messages.common.saving : a.submit}</Button>
        </div>
      </form>
    {/if}
  </SheetContent>
</Sheet>

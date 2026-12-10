<script lang="ts">
// One menu item for the guest: variant, option groups (required ones marked), a note and the quantity. Adds a line to
// the order; the price shown is for the guest's eyes only, the server prices the order from the catalog.
import { formatIDR } from "@pos/ui";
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
import { fill } from "../catalog/text.js";
import {
  type CartLine,
  checkChoice,
  lineKey,
  MAX_LINE_NOTE,
  MAX_QTY_PER_LINE,
  type MenuProduct,
  toggleOption,
} from "./cart.js";

let {
  product,
  open = $bindable(false),
  onadd,
}: { product: MenuProduct; open: boolean; onadd: (line: CartLine) => void } = $props();

const m = messages.qrOrder.item;
let variantId = $state("");
let picked = $state<Record<string, string[]>>({});
let note = $state("");
let qty = $state(1);
let tried = $state(false);

$effect(() => {
  if (open) {
    variantId = product.variants[0]?.id ?? "";
    picked = Object.fromEntries(product.modifier_groups.map((g) => [g.id, []]));
    note = "";
    qty = 1;
    tried = false;
  }
});

const variant = $derived(product.variants.find((v) => v.id === variantId) ?? product.variants[0]);
const problems = $derived(checkChoice(product.modifier_groups, picked));
const optionIds = $derived(product.modifier_groups.flatMap((g) => picked[g.id] ?? []));
const options = $derived(
  product.modifier_groups.flatMap((g) => g.options.filter((o) => (picked[g.id] ?? []).includes(o.id))),
);
const modifiersTotal = $derived(options.reduce((s, o) => s + o.price_delta, 0));
const unit = $derived((variant?.price ?? 0) + modifiersTotal);

function add() {
  tried = true;
  if (!variant || Object.keys(problems).length > 0) return;
  onadd({
    key: lineKey(variant.id, optionIds, note),
    product_id: product.id,
    product_name: product.name,
    variant_id: variant.id,
    variant_name: variant.name,
    unit_price: variant.price,
    modifier_ids: optionIds,
    modifier_names: options.map((o) => o.name),
    modifiers_total: modifiersTotal,
    qty,
    note: note.trim(),
  });
  open = false;
}
</script>

<Dialog bind:open>
  <DialogContent class="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-md" data-testid="qr-item">
    <DialogHeader>
      <DialogTitle>{product.name}</DialogTitle>
      <DialogDescription class="num">{formatIDR(unit)}</DialogDescription>
    </DialogHeader>

    {#if product.variants.length > 1}
      <fieldset class="grid gap-1.5">
        <legend class="text-[13px] font-semibold">{m.variant}</legend>
        {#each product.variants as v (v.id)}
          <label class="flex min-h-[48px] items-center justify-between gap-3 rounded-lg border border-border px-3 {variantId === v.id ? 'border-primary bg-secondary' : ''}">
            <span class="flex items-center gap-2 text-[15px]">
              <input type="radio" name="variant" value={v.id} bind:group={variantId} />{v.name}
            </span>
            <span class="num text-[14px] text-foreground-2">{formatIDR(v.price)}</span>
          </label>
        {/each}
      </fieldset>
    {/if}

    {#each product.modifier_groups as g (g.id)}
      <fieldset class="grid gap-1.5" data-testid="qr-group">
        <legend class="text-[13px] font-semibold">
          {g.name}
          <span class="font-normal text-muted-foreground">
            {g.min_select >= 1 ? fill(m.required, { min: String(g.min_select) }) : g.max_select > 1 ? fill(m.upTo, { max: String(g.max_select) }) : ""}
          </span>
        </legend>
        {#each g.options as o (o.id)}
          {@const on = (picked[g.id] ?? []).includes(o.id)}
          <button
            type="button"
            class="flex min-h-[48px] items-center justify-between gap-3 rounded-lg border px-3 text-start {on ? 'border-primary bg-secondary' : 'border-border'}"
            aria-pressed={on}
            onclick={() => (picked[g.id] = toggleOption(g, picked[g.id] ?? [], o.id))}
          >
            <span class="text-[15px]">{o.name}</span>
            {#if o.price_delta > 0}<span class="num text-[14px] text-foreground-2">+{formatIDR(o.price_delta)}</span>{/if}
          </button>
        {/each}
        {#if tried && problems[g.id]}<p class="text-[13px] text-destructive" role="alert">{m.unmet}</p>{/if}
      </fieldset>
    {/each}

    <label class="grid gap-1 text-[13px] font-semibold">
      {m.noteLabel}
      <Input bind:value={note} maxlength={MAX_LINE_NOTE} placeholder={m.notePlaceholder} autocomplete="off" />
    </label>

    <div class="flex items-center justify-between gap-3">
      <span class="text-[13px] font-semibold">{m.qty}</span>
      <div class="flex items-center gap-3">
        <Button type="button" variant="outline" class="size-11" aria-label={m.minus} disabled={qty <= 1} onclick={() => (qty -= 1)}>−</Button>
        <span class="num w-8 text-center text-[17px] font-semibold" data-testid="qr-item-qty">{qty}</span>
        <Button type="button" variant="outline" class="size-11" aria-label={m.plus} disabled={qty >= MAX_QTY_PER_LINE} onclick={() => (qty += 1)}>+</Button>
      </div>
    </div>

    <DialogFooter>
      <Button type="button" class="h-12 w-full text-[15px]" onclick={add} data-testid="qr-item-add">
        {m.addToOrder} · <span class="num">{formatIDR(unit * qty)}</span>
      </Button>
    </DialogFooter>
  </DialogContent>
</Dialog>

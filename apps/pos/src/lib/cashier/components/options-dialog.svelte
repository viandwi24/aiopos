<script lang="ts">
// Options sheet (CORE-09): the variant (when there are several) and every option group of the product, with the
// price each option adds. "Tambah" stays off until each required group has its choice (criterion 1); the unit
// price shown is variant + options, from `computeOrder` through `lineTotal` (never added up here).
import { formatIDR, OptionGroup, SegmentedControl } from "@pos/ui";
import { Button } from "@pos/ui/ui/button";
import * as Dialog from "@pos/ui/ui/dialog";
import { fill, messages } from "#lib";
import { lineTotal } from "../cart";
import { defaultVariant } from "../catalog";
import { checkSelection, emptySelection, productGroups, toggleOption, toLineModifiers } from "../modifiers";
import type { Catalog, CatalogProduct } from "../types";

const m = messages.kasir.options;

interface Props {
  product: CatalogProduct | null;
  catalog: Catalog;
  /** A scanned barcode names the variant already. */
  variantId?: string;
  onadd: (productId: string, variantId: string, selection: Record<string, string[]>) => "added" | "invalid";
  onclose: () => void;
}

let { product, catalog, variantId, onadd, onclose }: Props = $props();

let variant = $state("");
let selection = $state<Record<string, string[]>>({});
let tried = $state(false);

const groups = $derived(product ? productGroups(product, catalog) : []);
const problems = $derived(checkSelection(groups, selection));
const ok = $derived(Object.keys(problems).length === 0);
const chosen = $derived(product?.variants.find((v) => v.id === variant) ?? null);
const unit = $derived.by(() => {
  if (!chosen) return 0;
  const mods = toLineModifiers(groups, selection) ?? [];
  return lineTotal({
    id: "",
    product_id: "",
    variant_id: chosen.id,
    product_name: "",
    variant_name: "",
    category_id: null,
    qty_milli: 1000,
    unit_price: chosen.price,
    tax_exempt: false,
    note: "",
    status: "active",
    created_at: "",
    modifiers: mods,
  });
});
const variantOptions = $derived(
  (product?.variants ?? []).map((v) => ({
    value: v.id,
    label: `${v.name || product?.name} · ${formatIDR(v.price)}`,
  })),
);

// Each product starts fresh: its default (or scanned) variant, nothing chosen.
$effect(() => {
  if (!product) return;
  variant =
    variantId && product.variants.some((v) => v.id === variantId) ? variantId : defaultVariant(product).id;
  selection = emptySelection(productGroups(product, catalog));
  tried = false;
});

function tap(groupId: string, optionId: string): void {
  const g = groups.find((x) => x.id === groupId);
  if (!g) return;
  selection = { ...selection, [groupId]: toggleOption(g, selection[groupId] ?? [], optionId) };
}

function add(): void {
  tried = true;
  if (!product || !ok || !variant) return;
  onadd(product.id, variant, selection);
}
</script>

<Dialog.Root open={product !== null} onOpenChange={(o) => !o && onclose()}>
  <Dialog.Content showCloseButton={false} class="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-[560px]" data-testid="options-dialog">
    {#if product}
      <Dialog.Header>
        <Dialog.Title>{fill(m.title, { name: product.name })}</Dialog.Title>
        <Dialog.Description>{m.lead}</Dialog.Description>
      </Dialog.Header>
      {#if product.variants.length > 1}
        <div class="grid gap-1.5">
          <span class="text-[15px] font-semibold">{m.variant}</span>
          <SegmentedControl class="w-full flex-wrap [&>button]:flex-1" options={variantOptions} value={variant} label={m.variant} testid="options-variant" onchange={(v) => (variant = v)} />
        </div>
      {/if}
      {#each groups as g, gi (g.id)}
        <OptionGroup
          name={g.name}
          min={g.min_select}
          max={g.max_select}
          options={g.options.map((o) => ({ id: o.id, name: o.name, priceDelta: o.price_delta }))}
          selected={selection[g.id] ?? []}
          ontoggle={(id) => tap(g.id, id)}
          error={tried && problems[g.id] ? (problems[g.id] === "below_min" ? m.required : m.tooMany) : null}
          testid={`option-${gi}`}
        />
      {/each}
      <p class="num text-[13px] text-foreground-2" data-testid="options-unit">{fill(m.unitWith, { price: formatIDR(unit) })}</p>
      <Dialog.Footer class="gap-2">
        <Button variant="ghost" class="h-[48px]" onclick={onclose}>{m.cancel}</Button>
        <Button class="h-[56px] min-w-[200px] text-[16px] font-semibold" disabled={tried && !ok} data-testid="options-add" onclick={add}>
          {fill(m.addPrice, { price: formatIDR(unit) })}
        </Button>
      </Dialog.Footer>
    {/if}
  </Dialog.Content>
</Dialog.Root>

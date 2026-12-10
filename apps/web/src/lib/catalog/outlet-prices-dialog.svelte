<script lang="ts">
// "Harga per outlet" of one product (PKG-01): for each variant and outlet, the price that outlet sells at. An empty
// box means the outlet uses the variant's own price. Opened only when the business has two outlets or more.

import { formatIDR } from "@pos/ui";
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
import { businessStore } from "#lib/shell/instance.js";
import type { CatalogApi } from "./api.js";
import { problemText } from "./errors.js";
import { changed, type OutletPrice, overrideOf, readTyped, startText } from "./outlet-prices.js";
import type { Product } from "./summary.js";
import { fill } from "./text.js";

let {
  open = $bindable(false),
  product,
  api,
}: { open?: boolean; product: Product | null; api: CatalogApi } = $props();

const m = messages.catalog.outletPrices;
const outlets = $derived(businessStore.outlets);
const variants = $derived((product?.variants ?? []).filter((v) => !v.archived));

let saved = $state<OutletPrice[]>([]);
let typed = $state<Record<string, string>>({});
let busy = $state<string | null>(null);
let error = $state<string | null>(null);
let loading = $state(false);

const cell = (variantId: string, outletId: string) => `${variantId}|${outletId}`;

$effect(() => {
  if (!open || !product) return;
  const id = product.id;
  loading = true;
  error = null;
  void api.outletPrices(id).then((r) => {
    loading = false;
    if (!r.ok) {
      error = problemText(r.problem);
      return;
    }
    saved = r.data.items;
    typed = Object.fromEntries(saved.map((p) => [cell(p.variant_id, p.outlet_id), startText(p)]));
  });
});

async function save(variantId: string, outletId: string) {
  if (!product || busy) return;
  const key = cell(variantId, outletId);
  const want = readTyped(typed[key] ?? "");
  if (want.kind === "invalid") {
    error = m.invalid;
    return;
  }
  busy = key;
  error = null;
  if (want.kind === "clear") {
    const r = await api.clearOutletPrice(product.id, variantId, outletId);
    busy = null;
    if (!r.ok) {
      error = problemText(r.problem);
      return;
    }
    saved = saved.filter((p) => !(p.variant_id === variantId && p.outlet_id === outletId));
    toast.success(m.cleared);
    return;
  }
  const r = await api.setOutletPrice(product.id, variantId, outletId, want.price);
  busy = null;
  if (!r.ok) {
    error = problemText(r.problem);
    return;
  }
  saved = [...saved.filter((p) => !(p.variant_id === variantId && p.outlet_id === outletId)), r.data];
  typed[key] = startText(r.data);
  toast.success(m.saved);
}
</script>

<Dialog bind:open>
  <DialogContent class="max-h-[90vh] overflow-y-auto sm:max-w-xl">
    <DialogHeader>
      <DialogTitle>{fill(m.title, { name: product?.name ?? "" })}</DialogTitle>
      <DialogDescription>{m.description}</DialogDescription>
    </DialogHeader>
    {#if error}<Alert variant="destructive" role="alert"><AlertDescription>{error}</AlertDescription></Alert>{/if}
    {#each variants as v (v.id)}
      <section class="grid gap-2" aria-label={v.name} data-testid="outlet-price-variant">
        <h3 class="text-[13px] font-medium">
          {v.name} <span class="num text-muted-foreground">· {m.base} {formatIDR(v.price)}</span>
        </h3>
        <ul class="grid divide-y divide-border-2 rounded-lg border border-border">
          {#each outlets as o (o.id)}
            {@const key = cell(v.id, o.id)}
            <li class="flex items-center justify-between gap-3 px-3 py-2">
              <span class="text-[14px]">{o.name}</span>
              <span class="flex items-center gap-2">
                <Input
                  class="num w-32 text-end"
                  inputmode="numeric"
                  placeholder={String(v.price)}
                  disabled={loading}
                  aria-label={fill(m.priceOf, { outlet: o.name, variant: v.name })}
                  bind:value={typed[key]}
                  onkeydown={(e) => e.key === "Enter" && (e.preventDefault(), save(v.id, o.id))}
                />
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={busy !== null || !changed(typed[key] ?? "", overrideOf(saved, v.id, o.id))}
                  onclick={() => save(v.id, o.id)}
                >
                  {busy === key ? m.saving : m.save}
                </Button>
              </span>
            </li>
          {/each}
        </ul>
      </section>
    {/each}
    <p class="text-xs text-muted-foreground">{m.hint}</p>
    <DialogFooter>
      <Button type="button" variant="outline" onclick={() => (open = false)}>{m.close}</Button>
    </DialogFooter>
  </DialogContent>
</Dialog>

<script lang="ts">
// One bundle: its components (a variant and how many of it per bundle). A new bundle also makes its product (no stock
// tracking, one price); an existing one keeps its name and price from the catalog. Saved as a whole (PUT).
import { formatIDR } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { Input } from "@pos/ui/ui/input";
import { Sheet, SheetContent, SheetHeader, SheetTitle } from "@pos/ui/ui/sheet";
import { toast } from "@pos/ui/ui/sonner";
import { messages } from "#lib";
import { type CatalogApi } from "../catalog/api.js";
import { parseRupiah } from "../catalog/price.js";
import { fill } from "../catalog/text.js";
import { uuidv7 } from "../ids.js";
import { type Bundle, type BundlesApi, bundlesProblemText } from "./api.js";
import { costPreview, parseCount } from "./pure.js";

type Row = { variantId: string; label: string; qty: string; cost: number | null; onHand: string };

let {
  open = $bindable(),
  productId,
  api,
  catalog,
  onsaved,
}: {
  open: boolean;
  productId: string | null;
  api: BundlesApi;
  catalog: CatalogApi;
  onsaved: () => void;
} = $props();
const s = messages.bundles.form;

let existing = $state<Bundle | null>(null);
let name = $state("");
let price = $state("");
let rows = $state<Row[]>([]);
let query = $state("");
let found = $state<{ variantId: string; label: string; cost: number | null }[]>([]);
let error = $state<string | null>(null);
let busy = $state(false);
let shownFor = $state<string | null>(null);

const preview = $derived(costPreview(rows.map((r) => ({ qty: parseCount(r.qty) ?? 0, cost: r.cost }))));

$effect(() => {
  if (!open) {
    shownFor = null;
    return;
  }
  const key = productId ?? "new";
  if (shownFor === key) return;
  shownFor = key;
  error = null;
  existing = null;
  name = "";
  price = "";
  rows = [];
  query = "";
  found = [];
  if (!productId) return;
  void api.get(productId).then((r) => {
    if (!r.ok) {
      error = bundlesProblemText(r.problem);
      return;
    }
    existing = r.data;
    rows = r.data.components.map((c) => ({
      variantId: c.variant_id,
      label: c.variant_name ? `${c.product_name} · ${c.variant_name}` : c.product_name,
      qty: String(c.qty),
      cost: c.cost,
      onHand: c.track_stock ? c.on_hand : "",
    }));
  });
});

async function search() {
  const result = await catalog.listProducts({ q: query.trim() });
  if (!result.ok) return;
  found = (result.data.items ?? [])
    .filter((p) => p.id !== productId)
    .flatMap((p) =>
      p.variants
        .filter((v) => !v.archived)
        .map((v) => ({
          variantId: v.id,
          label: p.variants.length > 1 ? `${p.name} · ${v.name}` : p.name,
          cost: v.cost ?? null,
        })),
    );
}

function add(f: { variantId: string; label: string; cost: number | null }) {
  if (rows.some((r) => r.variantId === f.variantId)) return;
  rows = [...rows, { variantId: f.variantId, label: f.label, qty: "1", cost: f.cost, onHand: "" }];
}

async function submit(event: SubmitEvent) {
  event.preventDefault();
  if (busy) return;
  error = null;
  const components = [];
  for (const r of rows) {
    const qty = parseCount(r.qty);
    if (qty === null) {
      error = s.invalid;
      return;
    }
    components.push({ variant_id: r.variantId, qty });
  }
  if (components.length === 0) {
    error = s.noItems;
    return;
  }
  busy = true;
  let id = productId;
  let title = existing?.product_name ?? name.trim();
  if (!id) {
    const amount = parseRupiah(price);
    if (title === "" || amount === null) {
      busy = false;
      error = s.invalid;
      return;
    }
    id = uuidv7();
    const made = await catalog.createProduct({
      id,
      name: title,
      price: amount,
      kind: "item",
      track_stock: false,
      tax_exempt: false,
      ...(preview.complete && preview.total > 0 ? { cost: preview.total } : {}),
    });
    if (!made.ok) {
      busy = false;
      error = bundlesProblemText(made.problem);
      return;
    }
  }
  const result = await api.save(id, { components });
  busy = false;
  if (!result.ok) {
    error = bundlesProblemText(result.problem);
    return;
  }
  toast.success(fill(s.saved, { name: title }));
  open = false;
  onsaved();
}
</script>

<Sheet bind:open>
  <SheetContent side="right" class="overflow-y-auto sm:max-w-xl">
    <SheetHeader><SheetTitle>{existing ? fill(s.titleEdit, { name: existing.product_name }) : s.titleNew}</SheetTitle></SheetHeader>
    <form class="grid content-start gap-5 px-[22px] pb-[22px]" onsubmit={submit} novalidate data-testid="bundles-form">
      {#if error}<Alert variant="destructive" role="alert"><AlertDescription>{error}</AlertDescription></Alert>{/if}
      {#if productId}
        <p class="text-[13px] text-muted-foreground">{s.existingHint}{existing ? ` ${formatIDR(existing.price)}` : ""}</p>
      {:else}
        <div class="grid grid-cols-2 gap-2">
          <label class="grid gap-1 text-[13px]">{s.name}<Input bind:value={name} maxlength={120} placeholder={s.namePlaceholder} data-testid="bundles-name" /></label>
          <label class="grid gap-1 text-[13px]">{s.price}<Input inputmode="numeric" bind:value={price} class="font-mono" data-testid="bundles-price" /></label>
        </div>
        <p class="text-[12px] text-muted-foreground">{s.priceHint}</p>
      {/if}
      <section class="grid gap-3">
        <h3 class="text-[14px] font-medium">{s.itemsTitle}</h3>
        {#each rows as r, i (r.variantId)}
          <div class="flex items-end gap-2 rounded-lg border border-border p-3" data-testid="bundles-item">
            <div class="grid flex-1 gap-0.5 text-[13px]">
              <span>{r.label}</span>
              {#if r.onHand !== ""}<span class="text-[12px] text-muted-foreground">{fill(s.onHand, { n: r.onHand })}</span>{/if}
            </div>
            <label class="grid w-24 gap-1 text-[13px]">{s.qty}<Input inputmode="numeric" bind:value={r.qty} class="font-mono" /></label>
            <Button type="button" variant="ghost" size="sm" onclick={() => (rows = rows.filter((_, k) => k !== i))}>{s.removeItem}</Button>
          </div>
        {/each}
        <div class="grid gap-2 rounded-lg border border-dashed border-border p-3">
          <Input placeholder={s.search} bind:value={query} oninput={() => void search()} data-testid="bundles-search" />
          <ul class="grid gap-1">
            {#each found.slice(0, 8) as f (f.variantId)}
              <li><Button type="button" variant="ghost" class="w-full justify-start" onclick={() => add(f)}>{f.label}</Button></li>
            {:else}
              {#if query.trim() !== ""}<li class="text-[13px] text-muted-foreground">{s.noMatch}</li>{/if}
            {/each}
          </ul>
        </div>
      </section>
      {#if rows.length > 0}
        <p class="text-[13px]" data-testid="bundles-cost">{s.costPreview}: <span class="num">{formatIDR(preview.total)}</span>{#if !preview.complete} <span class="text-muted-foreground">{s.costPreviewPartial}</span>{/if}</p>
      {/if}
      <p class="text-[12px] text-muted-foreground">{s.stockHint}</p>
      <div class="flex justify-end gap-2">
        <Button type="button" variant="outline" onclick={() => (open = false)}>{messages.common.cancel}</Button>
        <Button type="submit" disabled={busy} data-testid="bundles-submit">{busy ? messages.common.saving : s.save}</Button>
      </div>
    </form>
  </SheetContent>
</Sheet>

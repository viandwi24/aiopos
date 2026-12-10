<script lang="ts">
// One variant's units: the base unit's name, extra units (name, how many base units, price, barcode, tiers) and the
// wholesale tiers of the base unit. Saved as a whole (PUT), so what the owner sees is what the cashier gets.
import { formatIDR } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { Input } from "@pos/ui/ui/input";
import { Sheet, SheetContent, SheetHeader, SheetTitle } from "@pos/ui/ui/sheet";
import { toast } from "@pos/ui/ui/sonner";
import { messages } from "#lib";
import { businessStore } from "#lib/shell/instance.js";
import { fill } from "../catalog/text.js";
import { uuidv7 } from "../ids.js";
import { type UnitsApi, type UnitsVariant, unitsProblemText } from "./api.js";
import { parseQty, parseRp, qtyText } from "./pure.js";

type TierRow = { qty: string; price: string };
// outlets: the price typed per outlet id; empty means the outlet sells the unit at its own price.
type UnitRow = {
  id: string;
  name: string;
  factor: string;
  price: string;
  barcode: string;
  tiers: TierRow[];
  outlets: Record<string, string>;
};

let {
  open = $bindable(),
  variantId,
  api,
  onsaved,
}: { open: boolean; variantId: string | null; api: UnitsApi; onsaved: () => void } = $props();
const s = messages.units.form;
// Price per outlet (PAR-06): only a business with two outlets or more has a choice to make.
const outlets = $derived(businessStore.outlets);
const perOutlet = $derived(outlets.length >= 2);

let detail = $state<UnitsVariant | null>(null);
let base = $state("");
let baseTiers = $state<TierRow[]>([]);
let rows = $state<UnitRow[]>([]);
let error = $state<string | null>(null);
let busy = $state(false);
let shownFor = $state<string | null>(null);

const toTiers = (t: { min_qty_milli: number; price: number }[]): TierRow[] =>
  t.map((x) => ({ qty: qtyText(x.min_qty_milli), price: String(x.price) }));

$effect(() => {
  if (!open || !variantId) {
    shownFor = null;
    return;
  }
  if (shownFor === variantId) return;
  shownFor = variantId;
  error = null;
  detail = null;
  void api.get(variantId).then((r) => {
    if (!r.ok) {
      error = unitsProblemText(r.problem);
      return;
    }
    detail = r.data;
    base = r.data.base_unit;
    baseTiers = toTiers(r.data.base_tiers);
    rows = r.data.units.map((u) => ({
      id: u.id,
      name: u.name,
      factor: qtyText(u.factor_milli),
      price: String(u.price),
      barcode: u.barcode ?? "",
      tiers: toTiers(u.tiers),
      outlets: Object.fromEntries((u.outlet_prices ?? []).map((p) => [p.outlet_id, String(p.price)])),
    }));
  });
});

function readTiers(list: TierRow[]) {
  const out: { min_qty_milli: number; price: number }[] = [];
  for (const t of list) {
    const q = parseQty(t.qty);
    const p = parseRp(t.price);
    if (q === null || p === null) return null;
    out.push({ min_qty_milli: q, price: p });
  }
  return out;
}

async function submit(event: SubmitEvent) {
  event.preventDefault();
  if (busy || !variantId || !detail) return;
  error = null;
  const bTiers = readTiers(baseTiers);
  const units = [];
  let ok = base.trim() !== "" && bTiers !== null;
  for (const r of rows) {
    const factor = parseQty(r.factor);
    const price = parseRp(r.price);
    const tiers = readTiers(r.tiers);
    const outletPrices: { outlet_id: string; price: number }[] = [];
    for (const [outletId, typed] of Object.entries(r.outlets)) {
      if (typed.trim() === "") continue;
      const p = parseRp(typed);
      if (p === null) ok = false;
      else outletPrices.push({ outlet_id: outletId, price: p });
    }
    if (r.name.trim() === "" || factor === null || price === null || tiers === null || !ok) {
      ok = false;
      break;
    }
    units.push({
      id: r.id,
      name: r.name.trim(),
      factor_milli: factor,
      price,
      barcode: r.barcode.trim() === "" ? null : r.barcode.trim(),
      tiers,
      // The sheet shows every outlet, so what it sends replaces the saved prices (an empty box clears one).
      ...(perOutlet ? { outlet_prices: outletPrices } : {}),
    });
  }
  if (!ok || bTiers === null) {
    error = s.invalid;
    return;
  }
  busy = true;
  const result = await api.save(variantId, { base_unit: base.trim(), base_tiers: bTiers, units });
  busy = false;
  if (!result.ok) {
    error = unitsProblemText(result.problem);
    return;
  }
  toast.success(fill(s.saved, { name: detail.product_name }));
  open = false;
  onsaved();
}
</script>

{#snippet tierEditor(list: TierRow[], onadd: () => void, onremove: (i: number) => void)}
  <div class="grid gap-2">
    {#each list as t, i (i)}
      <div class="flex items-end gap-2">
        <label class="grid flex-1 gap-1 text-[13px]">{s.minQty}<Input inputmode="decimal" bind:value={t.qty} class="font-mono" /></label>
        <label class="grid flex-1 gap-1 text-[13px]">{s.tierPrice}<Input inputmode="numeric" bind:value={t.price} class="font-mono" /></label>
        <Button type="button" variant="ghost" onclick={() => onremove(i)}>{s.removeTier}</Button>
      </div>
    {/each}
    <div><Button type="button" variant="outline" size="sm" onclick={onadd}>{s.addTier}</Button></div>
  </div>
{/snippet}

<Sheet bind:open>
  <SheetContent side="right" class="overflow-y-auto sm:max-w-xl">
    <SheetHeader><SheetTitle>{fill(s.title, { name: detail?.product_name ?? "" })}</SheetTitle></SheetHeader>
    {#if detail}
      <form class="grid content-start gap-5 px-[22px] pb-[22px]" onsubmit={submit} novalidate data-testid="units-form">
        {#if error}<Alert variant="destructive" role="alert"><AlertDescription>{error}</AlertDescription></Alert>{/if}
        <div class="grid gap-1">
          <label class="grid gap-1 text-[13px]">{s.base}<Input bind:value={base} maxlength={20} data-testid="units-base" /></label>
          <p class="text-[12px] text-muted-foreground">{s.baseHint} {s.basePrice}: {formatIDR(detail.base_price)}. {s.basePriceHint}</p>
        </div>
        <section class="grid gap-3">
          <h3 class="text-[14px] font-medium">{s.unitsTitle}</h3>
          {#each rows as r, i (r.id)}
            <div class="grid gap-3 rounded-lg border border-border p-3" data-testid="unit-row">
              <div class="grid grid-cols-2 gap-2">
                <label class="grid gap-1 text-[13px]">{s.unitName}<Input bind:value={r.name} maxlength={20} placeholder={s.unitNamePlaceholder} /></label>
                <label class="grid gap-1 text-[13px]">{s.factor}<Input inputmode="decimal" bind:value={r.factor} class="font-mono" /></label>
                <label class="grid gap-1 text-[13px]">{s.price}<Input inputmode="numeric" bind:value={r.price} class="font-mono" /></label>
                <label class="grid gap-1 text-[13px]">{s.barcode}<Input bind:value={r.barcode} class="font-mono" /></label>
              </div>
              <div class="grid gap-1">
                <p class="text-[13px] font-medium">{s.tiersTitle}</p>
                {@render tierEditor(r.tiers, () => (r.tiers = [...r.tiers, { qty: "", price: "" }]), (j) => (r.tiers = r.tiers.filter((_, k) => k !== j)))}
              </div>
              {#if perOutlet}
                <div class="grid gap-1" data-testid="unit-outlet-prices">
                  <p class="text-[13px] font-medium">{s.outletPrices}</p>
                  <p class="text-[12px] text-muted-foreground">{s.outletPricesHint}</p>
                  {#each outlets as o (o.id)}
                    <label class="flex items-center justify-between gap-3 text-[13px]">{o.name}
                      <Input inputmode="numeric" class="num w-36 text-end" placeholder={r.price} bind:value={r.outlets[o.id]} aria-label={fill(s.outletPriceOf, { outlet: o.name, unit: r.name })} />
                    </label>
                  {/each}
                </div>
              {/if}
              <div><Button type="button" variant="ghost" size="sm" onclick={() => (rows = rows.filter((_, k) => k !== i))}>{s.removeUnit}</Button></div>
            </div>
          {/each}
          <div><Button type="button" variant="outline" onclick={() => (rows = [...rows, { id: uuidv7(), name: "", factor: "", price: "", barcode: "", tiers: [], outlets: {} }])} data-testid="unit-add">{s.addUnit}</Button></div>
        </section>
        <section class="grid gap-2">
          <h3 class="text-[14px] font-medium">{s.tiersTitle} ({base || "…"})</h3>
          <p class="text-[12px] text-muted-foreground">{s.tiersHint}</p>
          {@render tierEditor(baseTiers, () => (baseTiers = [...baseTiers, { qty: "", price: "" }]), (j) => (baseTiers = baseTiers.filter((_, k) => k !== j)))}
        </section>
        <div class="flex justify-end gap-2">
          <Button type="button" variant="outline" onclick={() => (open = false)}>{messages.common.cancel}</Button>
          <Button type="submit" disabled={busy} data-testid="units-submit">{busy ? messages.common.saving : s.save}</Button>
        </div>
      </form>
    {:else if error}
      <div class="px-[22px]"><Alert variant="destructive" role="alert"><AlertDescription>{error}</AlertDescription></Alert></div>
    {/if}
  </SheetContent>
</Sheet>

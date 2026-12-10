<script lang="ts">
// The "Satuan" section of the product sheet (PAR-06): per variant, its base unit and extra units with factor and price,
// and a button that opens the unit sheet to add or change them. Shown only while the module Satuan dan grosir is on;
// the same screen as /admin/satuan, so what the owner saves here is what that page lists.
import { formatIDR } from "@pos/ui";
import { Button } from "@pos/ui/ui/button";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { fill } from "../catalog/text.js";
import { UnitsApi, type UnitsVariant } from "./api.js";
import { qtyText } from "./pure.js";
import UnitSheet from "./unit-sheet.svelte";

let { variants }: { variants: { id: string; name: string }[] } = $props();
const s = messages.units.section;
const api = new UnitsApi(makeApiClient(), () => session.businessId);

let details = $state<Record<string, UnitsVariant>>({});
let sheetOpen = $state(false);
let editing = $state<string | null>(null);

async function load() {
  const next: Record<string, UnitsVariant> = {};
  await Promise.all(
    variants.map(async (v) => {
      const r = await api.get(v.id);
      if (r.ok) next[v.id] = r.data;
    }),
  );
  details = next;
}

$effect(() => {
  void variants.map((v) => v.id).join(",");
  void load();
});

function edit(id: string) {
  editing = id;
  sheetOpen = true;
}

function summary(d: UnitsVariant | undefined): string {
  if (!d?.configured) return s.none;
  const extra = d.units.map((u) =>
    fill(s.unitLine, {
      name: u.name,
      factor: qtyText(u.factor_milli),
      base: d.base_unit,
      price: formatIDR(u.price),
    }),
  );
  return [fill(s.base, { base: d.base_unit }), ...extra].join(" · ");
}
</script>

<section class="grid gap-2" aria-label={s.title} data-testid="product-units-section">
  <h3 class="text-[13px] font-medium">{s.title}</h3>
  <ul class="grid divide-y divide-border-2 rounded-lg border border-border">
    {#each variants as v (v.id)}
      <li class="flex items-center justify-between gap-3 px-3 py-2">
        <span class="grid">
          {#if variants.length > 1}<span class="text-[13px] font-medium">{v.name}</span>{/if}
          <span class="text-[13px] text-muted-foreground" data-testid="product-units-summary">{summary(details[v.id])}</span>
        </span>
        <Button type="button" size="sm" variant="outline" onclick={() => edit(v.id)} data-testid="product-units-edit">{s.edit}</Button>
      </li>
    {/each}
  </ul>
  <p class="text-xs text-muted-foreground">{s.hint}</p>
</section>

<UnitSheet bind:open={sheetOpen} variantId={editing} {api} onsaved={load} />

<script lang="ts">
// Slot cashier.product_unit_picker: the choice of unit for a product that has extra units. Tapping a unit adds the
// product in it (the base unit is listed first). Nothing shows for a product without extra units, so the sale screen
// stays as quiet as without the module. The component also keeps the unit setups in memory for the engine.
import { formatIDR } from "@pos/ui";
import { Button } from "@pos/ui/ui/button";
import * as Dialog from "@pos/ui/ui/dialog";
import { fill } from "#lib";
import { formatQty } from "../../cashier/cart";
import { getModuleHost } from "../../cashier/module-host.svelte";
import "./hook";
import { unitsMessages as m } from "./messages";
import { UNITS_TABLE, type VariantUnitsRow } from "./rows";
import { clearUnits, rowOf, setUnits } from "./state";

let {
  pick = null,
  onchoose,
  onclose,
}: {
  pick?: { productId: string; variantId: string } | null;
  onchoose: (productId: string, variantId: string, unitId: string | null) => void;
  onclose: () => void;
} = $props();

const host = $derived(getModuleHost());
let loaded = $state(0);

$effect(() => {
  if (!host) return;
  void host.syncTick();
  void host.store.list<VariantUnitsRow>(UNITS_TABLE).then((rows) => {
    setUnits(rows);
    loaded += 1;
  });
});

// The module going off (this component leaves the slot) empties what the engine can ask.
$effect(() => () => clearUnits());

const product = $derived(host?.state().catalog.products.find((p) => p.id === pick?.productId) ?? null);
const variant = $derived(product?.variants.find((v) => v.id === pick?.variantId) ?? null);
const row = $derived.by(() => {
  void loaded;
  return pick ? rowOf(pick.variantId) : undefined;
});
</script>

<Dialog.Root open={pick !== null && product !== null && row !== undefined} onOpenChange={(o) => !o && onclose()}>
  <Dialog.Content>
    {#if pick && product && variant && row}
      <Dialog.Header>
        <Dialog.Title>{fill(m.title, { name: product.name })}</Dialog.Title>
        <Dialog.Description>{m.description}</Dialog.Description>
      </Dialog.Header>
      <ul class="grid gap-2">
        <li>
          <Button
            variant="outline"
            class="h-[56px] w-full justify-between px-4 text-[15px]"
            data-testid="unit-option"
            onclick={() => onchoose(pick.productId, pick.variantId, null)}
          >
            <span>{row.base_unit}</span>
            <span class="num">{formatIDR(variant.price)}</span>
          </Button>
        </li>
        {#each row.units as u (u.id)}
          <li>
            <Button
              variant="outline"
              class="h-[56px] w-full justify-between px-4 text-[15px]"
              data-testid="unit-option"
              onclick={() => onchoose(pick.productId, pick.variantId, u.id)}
            >
              <span>{u.name} <span class="text-muted-foreground">({fill(m.holds, { factor: formatQty(u.factor_milli), base: row.base_unit })})</span></span>
              <span class="num">{formatIDR(u.price)}</span>
            </Button>
          </li>
        {/each}
      </ul>
      <Dialog.Footer>
        <Button variant="ghost" class="h-[48px]" onclick={onclose}>{m.cancel}</Button>
      </Dialog.Footer>
    {/if}
  </Dialog.Content>
</Dialog.Root>

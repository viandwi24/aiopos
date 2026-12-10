<script lang="ts">
// Slot cashier.order_header: the type of the customer on the cart, as one quiet chip ("Harga Reseller"). It shows
// only for a customer who has a type; without a customer, or without a type, the cart looks as without the module.
// This component also keeps the module's hooks fed: it loads the types and prices from the local store, remembers
// which type the cart is priced with, and asks the cashier to price the lines again when the customer changes.

import UsersThreeIcon from "phosphor-svelte/lib/UsersThree";
import { fill } from "#lib";
import { getModuleHost } from "../../cashier/module-host.svelte";
import type { Cart } from "../../cashier/types";
import { pinCart, pinnedType, shared } from "./hook";
import { PriceIndex } from "./logic";
import { priceTypesMessages as m } from "./messages";
import {
  CUSTOMER_TYPES_TABLE,
  type CustomerTypeRow,
  PRICES_TABLE,
  type PriceRow,
  TYPES_TABLE,
  type TypeRow,
} from "./rows";

let { cart }: { cart: Cart } = $props();

const host = $derived(getModuleHost());
let loaded = $state(false);
let version = $state(0);
let pinned = $state<string | null>(null);

$effect(() => {
  if (!host) return;
  void host.syncTick();
  void (async () => {
    const [types, prices, customers] = await Promise.all([
      host.store.list<TypeRow>(TYPES_TABLE),
      host.store.list<PriceRow>(PRICES_TABLE),
      host.store.list<CustomerTypeRow>(CUSTOMER_TYPES_TABLE),
    ]);
    shared.index = new PriceIndex(types, prices, customers);
    loaded = true;
    version++;
  })();
});

// Take the type when the customer is put on the cart, and price the lines again when it changed. Not before the
// local data is read (the type of the customer would be unknown), and not for a customer change that leaves the type
// as it was.
$effect(() => {
  void version;
  if (!loaded || !host) return;
  const changed = pinCart(cart.id, cart.customer?.id ?? null);
  pinned = pinnedType(cart.id);
  if (changed) host.reprice?.();
});

const typeName = $derived.by(() => {
  void version;
  return pinned ? shared.index.typeName(pinned) : null;
});
</script>

{#if typeName}
  <p class="flex min-h-[28px] items-center gap-1.5 text-[13px] text-foreground-2" data-testid="price-type-chip">
    <UsersThreeIcon aria-hidden="true" class="size-4 shrink-0" />
    <span class="min-w-0 truncate font-medium text-foreground">{fill(m.chip, { name: typeName })}</span>
  </p>
{/if}

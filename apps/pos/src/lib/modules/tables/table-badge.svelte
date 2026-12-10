<script lang="ts">
// Slot cashier.order_header: the table of the cart, one tap to choose or change it. Besides drawing the chip it keeps
// the tables module hooked to the cart (the label "Simpan" uses, sending the tables behind `order.save_open`) and
// holds the picker dialog that the other two slot components open. Nothing shows while the outlet has no tables.
import ArmchairIcon from "phosphor-svelte/lib/Armchair";
import { fill } from "#lib";
import { billHooks, getModuleHost } from "../../cashier/module-host.svelte";
import type { Cart } from "../../cashier/types";
import { tablesMessages as m } from "./messages";
import TablePicker from "./table-picker.svelte";
import { tablesUi } from "./tables-state.svelte";

let { cart }: { cart: Cart } = $props();

const host = $derived(getModuleHost());

// Reload when the device's data changed: bills, a sync run, the cart (its draft choice).
$effect(() => {
  if (!host) return;
  void host.state().bills;
  void host.syncTick();
  void tablesUi.reload(host);
});

$effect(() => {
  const h = host;
  if (!h) return;
  billHooks.labelFor = (id) => tablesUi.labelFor(id);
  billHooks.saved = (id) => tablesUi.saved(h, id);
  return () => {
    billHooks.labelFor = undefined;
    billHooks.saved = undefined;
  };
});

const names = $derived(tablesUi.tablesOf(cart).map((t) => t.name));
</script>

{#if tablesUi.tables.length > 0}
  <button
    type="button"
    class="flex min-h-[44px] w-full items-center gap-2 rounded-lg border px-3 text-start text-[14px] font-medium focus-visible:outline-2 focus-visible:outline-ring {names.length > 0 ? 'border-brand-soft-border bg-brand-soft text-brand-soft-text' : 'border-dashed border-border text-foreground-2 hover:bg-accent'}"
    data-testid="table-badge"
    onclick={() => tablesUi.open("pick", cart)}
  >
    <ArmchairIcon aria-hidden="true" class="size-5 shrink-0" />
    <span class="min-w-0 truncate">{names.length > 0 ? fill(m.chip, { name: names.join(" + ") }) : m.choose}</span>
  </button>
{/if}
<TablePicker />

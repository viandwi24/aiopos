<script lang="ts">
// Slot cashier.order_actions: "Pindah / gabung meja" for an open bill that already sits on a table. One tap opens the
// picker in joining mode, which also moves (choose one other table) and separates (leave one out).
import ArrowsLeftRightIcon from "phosphor-svelte/lib/ArrowsLeftRight";
import type { Cart } from "../../cashier/types";
import { tablesMessages as m } from "./messages";
import { tablesUi } from "./tables-state.svelte";

let { cart }: { cart: Cart } = $props();

const here = $derived(cart.open ? tablesUi.tablesOf(cart).length : 0);
</script>

{#if cart.open && here > 0}
  <div class="border-t border-border px-4 py-1.5">
    <button
      type="button"
      class="-ms-2 flex h-[48px] items-center gap-2 rounded-lg px-2 text-[14px] hover:bg-accent focus-visible:outline-2 focus-visible:outline-ring"
      data-testid="table-move"
      onclick={() => tablesUi.open("join", cart)}
    >
      <ArrowsLeftRightIcon aria-hidden="true" class="size-5" />{m.moveOrJoin}
    </button>
  </div>
{/if}

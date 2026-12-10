<script lang="ts">
// Slot cashier.nav: one entry in the cashier's Menu. It opens the kitchen screen over the sale screen.
import { Button } from "@pos/ui/ui/button";
import CookingPotIcon from "phosphor-svelte/lib/CookingPot";
import { openModuleScreen } from "../screen-state.svelte.js";
import { kitchenMessages as m } from "./messages.js";
import { KITCHEN_KEY } from "./rows.js";

// The menu hands its `close`, so the sheet is gone when the screen opens.
let { close }: { close?: () => void } = $props();

function open(): void {
  close?.();
  openModuleScreen(KITCHEN_KEY);
}
</script>

<Button variant="ghost" class="h-[56px] w-full justify-start gap-3 px-4 text-[15px] font-medium" onclick={open} data-testid="menu-kitchen">
  <CookingPotIcon aria-hidden="true" class="size-5" />{m.nav}
</Button>

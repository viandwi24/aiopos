<script lang="ts">
// Slot cashier.nav: "Denah meja" in the Menu sheet. The floor is a dialog (the picker, in browse mode) rather than
// a route, so the cashier engine is not opened a second time. The dialog itself is drawn by the header chip.

import { Button } from "@pos/ui/ui/button";
import TableIcon from "phosphor-svelte/lib/Table";
import { getModuleHost } from "../../cashier/module-host.svelte";
import { tablesMessages as m } from "./messages";
import { tablesUi } from "./tables-state.svelte";

let { close }: { close?: () => void } = $props();

const host = $derived(getModuleHost());

async function show(): Promise<void> {
  close?.();
  if (host) await tablesUi.reload(host);
  tablesUi.open("browse", host?.state().cart ?? null);
}
</script>

<Button variant="ghost" class="h-[56px] w-full justify-start gap-3 px-4 text-[15px] font-medium" data-testid="menu-tables" onclick={show}>
  <TableIcon aria-hidden="true" class="size-5" />{m.floor}
</Button>

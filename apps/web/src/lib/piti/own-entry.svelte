<script lang="ts">
// The entry point of the "Piti milik sendiri" module on the main screen: when the module is on it links to the keys
// screen, when off it says what it is and links to the modules page.
import { Button } from "@pos/ui/ui/button";
import { messages } from "#lib";
import Panel from "../ui/panel.svelte";

let { on }: { on: boolean } = $props();
const m = messages.piti.own;
</script>

<Panel title={m.entryTitle} testid="piti-own-entry">
  <p class="text-[13px] text-foreground-2">{on ? m.entryOn : m.entryOff}</p>
  <div>
    {#if on}
      <Button href="/admin/pembayaran/digital/piti-sendiri" data-testid="own-open">{m.open}</Button>
    {:else}
      <Button variant="outline" href="/admin/modul" data-testid="own-modules">{m.toModules}</Button>
    {/if}
  </div>
</Panel>

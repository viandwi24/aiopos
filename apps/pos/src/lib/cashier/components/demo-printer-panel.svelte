<script lang="ts">
import { Button } from "@pos/ui/ui/button";
import * as Dialog from "@pos/ui/ui/dialog";
import { fill, messages } from "#lib";
import type { DemoPrinter } from "../print/demo-printer";

const m = messages.kasir.demoPrinter;

interface Props {
  demo: DemoPrinter;
  /** Changes each time print state changes, so what the mock printer got is read again. */
  version: unknown;
}

let { demo, version }: Props = $props();

let offline = $state(false); // the demo printer starts switched on
let showing = $state(false);

// What the mock printer holds changes outside of Svelte; read it again when printing state moves.
const drawerOpens = $derived.by(() => {
  void version;
  return demo.printer.drawerOpens;
});
const preview = $derived.by(() => {
  void version;
  return demo.printer.preview;
});

function toggle() {
  offline = !offline;
  demo.setOffline(offline);
}
</script>

<div class="flex items-center gap-2 text-[13px] text-foreground-2" data-testid="demo-printer">
  <span>{m.label}</span>
  <Button variant="outline" class="h-[40px] px-3" aria-pressed={!offline} data-testid="demo-printer-toggle" onclick={toggle}>
    {offline ? m.off : m.on}
  </Button>
  <span class="num" data-testid="demo-drawer">{fill(m.drawer, { count: String(drawerOpens) })}</span>
  <Button variant="ghost" class="h-[40px] px-3" data-testid="demo-printer-show" onclick={() => (showing = true)}>{m.show}</Button>
</div>

<Dialog.Root bind:open={showing}>
  <Dialog.Content class="sm:max-w-[420px]" data-testid="demo-printer-preview">
    <Dialog.Header><Dialog.Title>{m.title}</Dialog.Title></Dialog.Header>
    {#if preview.trim() === ""}
      <p class="text-[14px] text-foreground-2">{m.empty}</p>
    {:else}
      <pre class="max-h-[60dvh] overflow-auto rounded-md bg-muted p-3 font-mono text-[12px] leading-tight" data-testid="demo-printer-text">{preview}</pre>
    {/if}
    <Dialog.Footer><Button variant="ghost" onclick={() => (showing = false)}>{m.close}</Button></Dialog.Footer>
  </Dialog.Content>
</Dialog.Root>

<script lang="ts">
// Slot cashier.nav: "Pesanan QR" in the Menu sheet with the number waiting. Opens the same list as the open-bill list.
import { Button } from "@pos/ui/ui/button";
import * as Dialog from "@pos/ui/ui/dialog";
import QrCodeIcon from "phosphor-svelte/lib/QrCode";
import { getModuleHost } from "../../cashier/module-host.svelte";
import { qrOrderMessages as m } from "./messages";
import PendingList from "./pending-list.svelte";
import { qrOrderUi } from "./state.svelte";

let { close }: { close?: () => void } = $props();

const host = $derived(getModuleHost());
let open = $state(false);

$effect(() => {
  if (!host) return;
  void host.syncTick();
  void qrOrderUi.reload(host);
});

function show(): void {
  close?.();
  open = true;
}
</script>

<Button variant="ghost" class="h-[56px] w-full justify-start gap-3 px-4 text-[15px] font-medium" data-testid="menu-qr-orders" onclick={show}>
  <QrCodeIcon aria-hidden="true" class="size-5" />{m.nav}
  {#if qrOrderUi.orders.length > 0}
    <span class="ms-auto rounded-full bg-brand px-2 text-[12px] text-brand-foreground" data-testid="qr-badge">{qrOrderUi.orders.length}</span>
  {/if}
</Button>

<Dialog.Root bind:open>
  <Dialog.Content showCloseButton={false} class="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-[560px]" data-testid="qr-orders-dialog">
    <Dialog.Header>
      <Dialog.Title>{m.title}</Dialog.Title>
      <Dialog.Description>{m.lead}</Dialog.Description>
    </Dialog.Header>
    <PendingList empty onaccepted={() => (open = false)} />
    <Dialog.Footer>
      <Button variant="ghost" class="h-[48px]" onclick={() => (open = false)}>{m.close}</Button>
    </Dialog.Footer>
  </Dialog.Content>
</Dialog.Root>

<script lang="ts">
// Slot cashier.order_header: always on the sale screen, so a new QR order is noticed at once: a toast when one arrives
// and a chip with the number waiting. Nothing shows while none waits. One tap opens the list.
import { Button } from "@pos/ui/ui/button";
import * as Dialog from "@pos/ui/ui/dialog";
import QrCodeIcon from "phosphor-svelte/lib/QrCode";
import { fill } from "#lib";
import { toast } from "#lib/toast.svelte.js";
import { getModuleHost } from "../../cashier/module-host.svelte";
import { billLabel } from "./logic";
import { qrOrderMessages as m } from "./messages";
import PendingList from "./pending-list.svelte";
import { qrOrderUi } from "./state.svelte";

const host = $derived(getModuleHost());
let open = $state(false);

$effect(() => {
  if (!host) return;
  void host.syncTick();
  void qrOrderUi.reload(host).then((fresh) => {
    for (const o of fresh) toast(fill(m.arrived, { label: billLabel(o) }));
  });
});
</script>

{#if qrOrderUi.orders.length > 0}
  <button
    type="button"
    class="flex min-h-[44px] w-full items-center gap-2 rounded-lg border border-brand-soft-border bg-brand-soft px-3 text-start text-[14px] font-medium text-brand-soft-text focus-visible:outline-2 focus-visible:outline-ring"
    data-testid="qr-chip"
    onclick={() => (open = true)}
  >
    <QrCodeIcon aria-hidden="true" class="size-5 shrink-0" />
    <span class="min-w-0 truncate">{fill(m.chip, { count: String(qrOrderUi.orders.length) })}</span>
  </button>
{/if}

<Dialog.Root bind:open>
  <Dialog.Content showCloseButton={false} class="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-[560px]" data-testid="qr-chip-dialog">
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

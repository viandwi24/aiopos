<script lang="ts">
// Slot cashier.payment_panel: one button for the channel's own settlement method ("Saldo GoFood"), a manual method
// the owner already made in Metode bayar. Shows only for a cart with a channel whose method this till has.
import { formatIDR } from "@pos/ui";
import { Button } from "@pos/ui/ui/button";
import WalletIcon from "phosphor-svelte/lib/Wallet";
import { fill } from "#lib";
import { amountDue } from "../../cashier/cart";
import { getModuleHost } from "../../cashier/module-host.svelte";
import { settlementMethod } from "./logic";
import { onlineMessages as m } from "./messages";
import { onlineUi } from "./state.svelte";

const host = $derived(getModuleHost());
let busy = $state(false);

$effect(() => {
  if (!host) return;
  void host.syncTick();
  void onlineUi.reload(host);
});

const cart = $derived(host?.state().cart ?? null);
const method = $derived(settlementMethod(onlineUi.channelOf(cart), host?.state().paymentMethods ?? []));
const due = $derived(cart ? amountDue(cart) : 0);

async function pay(): Promise<void> {
  if (!host?.payWith || !method || busy || due <= 0) return;
  busy = true;
  try {
    await host.payWith(method, due);
  } finally {
    busy = false;
  }
}
</script>

{#if method && due > 0}
  <Button variant="outline" class="h-[56px] justify-between px-4 text-[15px]" disabled={busy} data-testid="channel-pay" onclick={pay}>
    <span class="flex items-center gap-2"><WalletIcon aria-hidden="true" class="size-5" />{fill(m.payWith, { method: method.name })}</span>
    <span class="num text-foreground-2">{formatIDR(due)}</span>
  </Button>
{/if}

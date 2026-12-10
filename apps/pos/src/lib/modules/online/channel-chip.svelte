<script lang="ts">
// Slot cashier.order_header: the sales channel of the cart (GoFood, GrabFood, ...), one tap to choose it. Nothing shows
// while the owner has made no channel. Choosing a channel re-prices the lines not saved yet with the channel's price
// list (the cashier's price hook, state.svelte.ts); the money maths is untouched.
import { Button } from "@pos/ui/ui/button";
import * as Dialog from "@pos/ui/ui/dialog";
import { Input } from "@pos/ui/ui/input";
import MotorcycleIcon from "phosphor-svelte/lib/Motorcycle";
import { fill } from "#lib";
import { getModuleHost } from "../../cashier/module-host.svelte";
import type { Cart } from "../../cashier/types";
import { onlineMessages as m } from "./messages";
import { onlineUi } from "./state.svelte";

let { cart }: { cart: Cart } = $props();

const host = $derived(getModuleHost());
let open = $state(false);
let ref = $state("");
let note = $state<string | null>(null);

// Reload when the device's data changed: a sync run, the cart on screen.
$effect(() => {
  if (!host) return;
  void host.syncTick();
  void onlineUi.reload(host);
});

const channel = $derived(onlineUi.channelOf(cart));
const draft = $derived(onlineUi.draftOf(cart));

function show(): void {
  ref = draft?.external_ref ?? "";
  note = null;
  open = true;
}

async function choose(id: string | null): Promise<void> {
  if (!host) return;
  if (await onlineUi.choose(host, cart, id, ref)) open = false;
  else note = m.failed;
}
</script>

{#if onlineUi.channels.length > 0}
  <button
    type="button"
    class="flex min-h-[44px] w-full items-center gap-2 rounded-lg border px-3 text-start text-[14px] font-medium focus-visible:outline-2 focus-visible:outline-ring {channel ? 'border-brand-soft-border bg-brand-soft text-brand-soft-text' : 'border-dashed border-border text-foreground-2 hover:bg-accent'}"
    data-testid="channel-chip"
    onclick={show}
  >
    <MotorcycleIcon aria-hidden="true" class="size-5 shrink-0" />
    <span class="min-w-0 truncate">{channel ? fill(m.chip, { name: channel.name }) : m.chooseChannel}</span>
  </button>
{/if}

<Dialog.Root bind:open>
  <Dialog.Content showCloseButton={false} class="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-[480px]" data-testid="channel-picker">
    <Dialog.Header>
      <Dialog.Title>{m.pickTitle}</Dialog.Title>
      <Dialog.Description>{m.pickLead}</Dialog.Description>
    </Dialog.Header>
    <ul class="grid gap-2">
      {#each onlineUi.channels as c (c.id)}
        <li>
          <Button
            variant={draft?.channel_id === c.id ? "default" : "outline"}
            class="h-[52px] w-full justify-start px-4 text-[15px]"
            aria-pressed={draft?.channel_id === c.id}
            data-testid="channel-option"
            onclick={() => choose(c.id)}>{c.name}</Button
          >
        </li>
      {/each}
      {#if !cart.open}
        <li>
          <Button variant="ghost" class="h-[48px] w-full justify-start px-4 text-[15px]" data-testid="channel-none" onclick={() => choose(null)}>{m.noChannel}</Button>
        </li>
      {/if}
    </ul>
    <label class="grid gap-1 text-[13px] text-foreground-2">
      {m.refLabel}
      <Input bind:value={ref} maxlength={100} placeholder={m.refPlaceholder} class="h-[48px] text-[15px]" data-testid="channel-ref" />
    </label>
    <p class="text-[12px] text-foreground-2">{m.priceNote}</p>
    {#if note}<p class="text-[13px] text-warning-text" role="status">{note}</p>{/if}
    <Dialog.Footer>
      <Button variant="ghost" class="h-[48px]" onclick={() => (open = false)}>{m.cancel}</Button>
    </Dialog.Footer>
  </Dialog.Content>
</Dialog.Root>

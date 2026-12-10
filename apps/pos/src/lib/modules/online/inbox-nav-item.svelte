<script lang="ts">
// Slot cashier.nav: "Pesanan online" in the Menu sheet, with the number of incoming orders waiting. The list is a
// dialog; "Terima" fills the empty cart with the order's items at the provider's prices, and the cashier saves or
// pays as usual (the decision is queued with that). Shows only while the module is on (the slot) and there is
// something to see or a channel exists.

import { formatIDR } from "@pos/ui";
import { Button } from "@pos/ui/ui/button";
import * as Dialog from "@pos/ui/ui/dialog";
import MotorcycleIcon from "phosphor-svelte/lib/Motorcycle";
import { fill } from "#lib";
import { getModuleHost } from "../../cashier/module-host.svelte";
import { onlineMessages as m } from "./messages";
import { onlineUi } from "./state.svelte";

let { close }: { close?: () => void } = $props();

const host = $derived(getModuleHost());
let open = $state(false);
let note = $state<string | null>(null);

$effect(() => {
  if (!host) return;
  void host.syncTick();
  void onlineUi.reload(host);
});

const channelName = (id: string): string => onlineUi.channels.find((c) => c.id === id)?.name ?? "";

function show(): void {
  close?.();
  note = null;
  open = true;
}

async function accept(id: string): Promise<void> {
  const inbound = onlineUi.inbound.find((i) => i.id === id);
  if (!host || !inbound) return;
  const r = await onlineUi.accept(host, inbound);
  if (r === "ok") open = false;
  else
    note =
      r === "unknown_item"
        ? m.unknownItem
        : r === "ambiguous_price"
          ? m.ambiguousPrice
          : r === "cart_busy"
            ? m.cartBusy
            : m.decideFailed;
}

async function reject(id: string): Promise<void> {
  const inbound = onlineUi.inbound.find((i) => i.id === id);
  if (!host || !inbound) return;
  note = (await onlineUi.reject(host, inbound)) ? null : m.decideFailed;
}
</script>

{#if onlineUi.channels.length > 0 || onlineUi.inbound.length > 0}
  <Button variant="ghost" class="h-[56px] w-full justify-start gap-3 px-4 text-[15px] font-medium" data-testid="menu-online" onclick={show}>
    <MotorcycleIcon aria-hidden="true" class="size-5" />{m.inbox}
    {#if onlineUi.inbound.length > 0}
      <span class="ms-auto rounded-full bg-brand px-2 text-[12px] text-brand-foreground" data-testid="online-badge">{onlineUi.inbound.length}</span>
    {/if}
  </Button>
{/if}

<Dialog.Root bind:open>
  <Dialog.Content showCloseButton={false} class="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-[560px]" data-testid="online-inbox">
    <Dialog.Header>
      <Dialog.Title>{m.inboxTitle}</Dialog.Title>
      <Dialog.Description>{m.inboxLead}</Dialog.Description>
    </Dialog.Header>
    {#if onlineUi.inbound.length === 0}
      <p class="rounded-lg border border-dashed border-border px-4 py-6 text-center text-foreground-2" data-testid="online-empty">{m.inboxEmpty}</p>
    {:else}
      <ul class="grid gap-2">
        {#each onlineUi.inbound as i (i.id)}
          <li class="grid gap-2 rounded-lg border border-border p-3" data-testid="online-order">
            <div class="flex items-baseline justify-between gap-2">
              <span class="text-[15px] font-semibold">{channelName(i.channel_id)}{i.external_ref ? ` · ${i.external_ref}` : ""}</span>
              <span class="num text-[15px]">{formatIDR(i.total)}</span>
            </div>
            <p class="text-[13px] text-foreground-2">
              {fill(m.lines, { count: String(i.lines.length) })}{i.customer_name ? ` · ${fill(m.from, { name: i.customer_name })}` : ""}
            </p>
            <ul class="text-[13px] text-foreground-2">
              {#each i.lines as l, n (n)}<li>{l.qty_milli / 1000} × {l.name}</li>{/each}
            </ul>
            {#if i.note}<p class="text-[13px]">{i.note}</p>{/if}
            <div class="flex gap-2">
              <Button class="h-[48px] flex-1" data-testid="online-accept" onclick={() => accept(i.id)}>{m.accept}</Button>
              <Button variant="outline" class="h-[48px]" data-testid="online-reject" onclick={() => reject(i.id)}>{m.reject}</Button>
            </div>
          </li>
        {/each}
      </ul>
    {/if}
    {#if note}<p class="text-[13px] text-warning-text" role="status" data-testid="online-note">{note}</p>{/if}
    <Dialog.Footer>
      <Button variant="ghost" class="h-[48px]" onclick={() => (open = false)}>{m.close}</Button>
    </Dialog.Footer>
  </Dialog.Content>
</Dialog.Root>

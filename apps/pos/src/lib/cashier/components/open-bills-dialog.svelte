<script lang="ts">
// K-10: the open bills of the outlet (CORE-14), from the last pull with the pending outbox laid over, updated live
// while the stream is open. Each row shows the label, number, items, total, what was paid and who holds it.
import { formatIDR } from "@pos/ui";
import { Slot } from "@pos/ui/modules";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import * as Dialog from "@pos/ui/ui/dialog";
import LockSimpleIcon from "phosphor-svelte/lib/LockSimple";
import MagnifyingGlassIcon from "phosphor-svelte/lib/MagnifyingGlass";
import { fill, messages } from "#lib";
import type { StreamState } from "../../api/stream";
import { billTotals, liveClaim, type OpenBill } from "../openbill";

const m = messages.kasir.bills;

interface Props {
  open: boolean;
  bills: OpenBill[];
  deviceId: string;
  /** The bill on screen, if any. */
  currentId: string | null;
  online: boolean;
  live: StreamState;
  onpick: (id: string) => void;
}

let { open = $bindable(), bills, deviceId, currentId, online, live, onpick }: Props = $props();

let query = $state("");
$effect(() => {
  if (open) query = "";
});

const shown = $derived(
  bills.filter((b) => {
    const q = query.trim().toLowerCase();
    return q === "" || b.label.toLowerCase().includes(q) || b.number.toLowerCase().includes(q);
  }),
);
const status = $derived(!online ? m.offline : live === "live" ? m.live : m.connecting);
</script>

<Dialog.Root bind:open>
  <Dialog.Content showCloseButton={false} class="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-[640px]" data-testid="open-bills">
    {#if open}
      <Dialog.Header>
        <Dialog.Title>{m.title}</Dialog.Title>
        <Dialog.Description>{m.lead}</Dialog.Description>
      </Dialog.Header>
      <p class="text-[12px] text-foreground-2" role="status" data-testid="open-bills-status">{status}</p>
      <!-- Modules' own waiting requests (QR orders to accept) above the bills. -->
      <Slot name="cashier.bill_list" props={{ onaccepted: () => (open = false) }} />
      {#if bills.length > 4}
        <label class="relative">
          <span class="sr-only">{m.search}</span>
          <MagnifyingGlassIcon aria-hidden="true" class="pointer-events-none absolute start-3 top-1/2 size-5 -translate-y-1/2 text-muted-foreground" />
          <input type="search" class="h-[48px] w-full rounded-lg border border-border bg-muted ps-10 pe-3 text-[15px] focus-visible:border-ring focus-visible:outline-2 focus-visible:outline-ring" placeholder={m.search} data-no-scan bind:value={query} />
        </label>
      {/if}
      {#if shown.length === 0}
        <Alert><AlertDescription data-testid="open-bills-empty">{m.empty}</AlertDescription></Alert>
      {:else}
        <ul class="grid max-h-[60dvh] overflow-y-auto rounded-lg border border-border" data-testid="open-bills-list">
          {#each shown as b (b.id)}
            {@const claim = liveClaim(b, new Date())}
            {@const t = billTotals(b)}
            <li class="border-b border-border-2 last:border-b-0">
              <button
                type="button"
                class="flex min-h-[64px] w-full items-center justify-between gap-3 px-3 py-2 text-start hover:bg-accent focus-visible:outline-2 focus-visible:outline-ring {b.id === currentId ? 'bg-brand-soft' : ''}"
                data-testid="open-bill-row"
                onclick={() => {
                  open = false;
                  onpick(b.id);
                }}
              >
                <span class="grid min-w-0 gap-0.5">
                  <span class="truncate text-[15px] font-semibold">{b.label}</span>
                  <span class="text-[12px] text-foreground-2"><span class="num">{b.number}</span> · {fill(m.items, { count: b.lines.length })}{#if b.paid_total > 0} · {fill(m.paid, { amount: formatIDR(b.paid_total) })}{/if}</span>
                  {#if claim}
                    <span class="inline-flex items-center gap-1 text-[12px] {claim.device_id === deviceId ? 'text-foreground-2' : 'text-warning-text'}" data-testid="open-bill-claim">
                      <LockSimpleIcon aria-hidden="true" class="size-4" />{claim.device_id === deviceId ? m.here : fill(m.heldBy, { device: claim.device_code })}
                    </span>
                  {/if}
                </span>
                <span class="num text-[16px] font-semibold">{formatIDR(t.total)}</span>
              </button>
            </li>
          {/each}
        </ul>
      {/if}
      <Dialog.Footer>
        <Button variant="outline" class="h-[48px]" onclick={() => (open = false)}>{m.close}</Button>
      </Dialog.Footer>
    {/if}
  </Dialog.Content>
</Dialog.Root>

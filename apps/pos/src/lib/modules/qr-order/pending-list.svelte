<script lang="ts">
// The QR orders waiting for the cashier, one tap to accept (a bill is made, the kitchen is told) or reject. Drawn in
// the open-bill list (slot cashier.bill_list) and in the dialog of the nav item and the header chip: the same list.
import { formatIDR } from "@pos/ui";
import { Button } from "@pos/ui/ui/button";
import { fill } from "#lib";
import { toast } from "#lib/toast.svelte.js";
import { getModuleHost } from "../../cashier/module-host.svelte";
import { chimeMuted, setChimeMuted } from "./chime";
import { billLabel } from "./logic";
import { qrOrderMessages as m } from "./messages";
import type { QrOrderRow } from "./rows";
import { qrOrderUi } from "./state.svelte";

let { onaccepted, empty = false }: { onaccepted?: () => void; empty?: boolean } = $props();

const host = $derived(getModuleHost());
let busy = $state<string | null>(null);
let muted = $state(chimeMuted());

function toggleSound(): void {
  muted = !muted;
  setChimeMuted(muted);
}

$effect(() => {
  if (!host) return;
  void host.syncTick();
  void qrOrderUi.reload(host);
});

async function accept(o: QrOrderRow): Promise<void> {
  if (!host || busy) return;
  busy = o.id;
  const ok = await qrOrderUi.accept(host, o);
  busy = null;
  if (ok) {
    toast.success(fill(o.pay ? m.acceptedPaid : m.accepted, { label: billLabel(o) }));
    onaccepted?.();
  } else toast.error(m.failed);
}

async function reject(o: QrOrderRow): Promise<void> {
  if (!host || busy) return;
  busy = o.id;
  const ok = await qrOrderUi.reject(host, o);
  busy = null;
  if (ok) toast.success(fill(m.rejected, { label: billLabel(o) }));
  else toast.error(m.failed);
}
</script>

{#if qrOrderUi.orders.length > 0}
  <section class="grid gap-2" data-testid="qr-pending">
    <div class="flex items-center justify-between gap-2">
      <h3 class="text-[13px] font-semibold text-foreground-2">{m.listTitle}</h3>
      <button type="button" class="text-[12px] text-foreground-2 underline" data-testid="qr-sound" onclick={toggleSound}>{muted ? m.soundOff : m.soundOn}</button>
    </div>
    <ul class="grid gap-2">
      {#each qrOrderUi.orders as o (o.id)}
        <li class="grid gap-2 rounded-lg border border-brand-soft-border bg-brand-soft p-3" data-testid="qr-pending-order">
          <div class="flex items-baseline justify-between gap-2">
            <span class="text-[15px] font-semibold">{o.table_name}{o.customer_name ? ` · ${fill(m.from, { name: o.customer_name })}` : ""}</span>
            <span class="num text-[15px]">{formatIDR(o.subtotal)}</span>
          </div>
          <ul class="text-[13px] text-foreground-2">
            {#each o.lines as l (l.id)}
              <li>{l.qty} × {l.product_name}{l.variant_name ? ` · ${l.variant_name}` : ""}{l.modifiers.length ? ` (${l.modifiers.map((x) => x.name).join(", ")})` : ""}{l.note ? ` — “${l.note}”` : ""}</li>
            {/each}
          </ul>
          {#if o.pay}
            <p class="rounded-md bg-success-soft px-2 py-1 text-[13px] font-medium text-success-text" data-testid="qr-paid">{m.paid} · {formatIDR(o.pay.total)}<span class="block font-normal">{m.paidHint}</span></p>
          {/if}
          {#if o.note}<p class="text-[13px]"><span class="font-medium">{m.noteLabel}:</span> {o.note}</p>{/if}
          <div class="flex gap-2">
            <Button class="h-[48px] flex-1" disabled={busy !== null} data-testid="qr-accept" onclick={() => accept(o)}>{m.accept}</Button>
            <Button variant="outline" class="h-[48px]" disabled={busy !== null} data-testid="qr-reject" onclick={() => reject(o)}>{m.reject}</Button>
          </div>
        </li>
      {/each}
    </ul>
  </section>
{:else if empty}
  <p class="rounded-lg border border-dashed border-border px-4 py-6 text-center text-foreground-2" data-testid="qr-pending-empty">{m.empty}</p>
{/if}

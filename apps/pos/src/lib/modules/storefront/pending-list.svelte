<script lang="ts">
// The online shop orders waiting for a bill, drawn in the open-bill list (slot cashier.bill_list). One tap makes the bill;
// a QRIS-paid order's bill opens with its payment already counted.
import { formatIDR } from "@pos/ui";
import { Button } from "@pos/ui/ui/button";
import { fill } from "#lib";
import { toast } from "#lib/toast.svelte.js";
import { getModuleHost } from "../../cashier/module-host.svelte";
import { billLabel } from "./logic";
import { storefrontMessages as m } from "./messages";
import type { StorefrontOrderRow } from "./rows";
import { storefrontUi } from "./state.svelte";

let { onaccepted }: { onaccepted?: () => void } = $props();

const host = $derived(getModuleHost());
let busy = $state<string | null>(null);

$effect(() => {
  if (!host) return;
  void host.syncTick();
  void storefrontUi.reload(host);
});

async function make(o: StorefrontOrderRow): Promise<void> {
  if (!host || busy) return;
  busy = o.id;
  const ok = await storefrontUi.makeBill(host, o);
  busy = null;
  if (ok) {
    toast.success(fill(o.intent_id ? m.madePaid : m.made, { label: billLabel(o) }));
    onaccepted?.();
  } else toast.error(m.failed);
}
</script>

{#if storefrontUi.orders.length > 0}
  <section class="grid gap-2" data-testid="storefront-pending">
    <h3 class="text-[13px] font-semibold text-foreground-2">{m.listTitle}</h3>
    <ul class="grid gap-2">
      {#each storefrontUi.orders as o (o.id)}
        <li class="grid gap-2 rounded-lg border border-brand-soft-border bg-brand-soft p-3" data-testid="storefront-pending-order">
          <div class="flex items-baseline justify-between gap-2">
            <span class="text-[15px] font-semibold">{o.code} · {o.fulfillment === "pickup" ? m.pickup : m.delivery}</span>
            <span class="num text-[15px]">{formatIDR(o.goods_total)}</span>
          </div>
          <ul class="text-[13px] text-foreground-2">
            {#each o.lines as l (l.id)}
              <li>{l.qty} × {l.product_name}{l.variant_name ? ` · ${l.variant_name}` : ""}</li>
            {/each}
          </ul>
          <p class="text-[13px] font-medium {o.payment_status === 'paid' ? 'text-success-text' : ''}" data-testid="storefront-paid">{o.payment_status === "paid" ? m.paid : m.unpaid}</p>
          <Button class="h-[48px]" disabled={busy !== null} data-testid="storefront-make-bill" onclick={() => make(o)}>{m.makeBill}</Button>
        </li>
      {/each}
    </ul>
  </section>
{/if}

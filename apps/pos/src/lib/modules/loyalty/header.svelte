<script lang="ts">
// Slot cashier.order_header: the points of the customer on the cart, and, when a scheduled promo applies, one line with
// one button ("Pakai"). Nothing shows without a customer and without an applicable promo, so the sale screen stays as
// quiet as without the module. The promo becomes an ordinary discount (reason `modul:promo:<id>`).
import { promoReason } from "@pos/contracts";
import { formatIDR } from "@pos/ui";
import { Button } from "@pos/ui/ui/button";
import MedalIcon from "phosphor-svelte/lib/Medal";
import TagIcon from "phosphor-svelte/lib/Tag";
import { fill } from "#lib";
import { toast } from "#lib/toast.svelte.js";
import { getModuleHost } from "../../cashier/module-host.svelte";
import type { Cart } from "../../cashier/types";
import { appliedPromoIds, bestOffer, tierOf } from "./logic";
import { loyaltyMessages as m } from "./messages";
import { loyaltyUi } from "./state.svelte";

let { cart }: { cart: Cart } = $props();

const host = $derived(getModuleHost());
let busy = $state(false);

$effect(() => {
  if (!host) return;
  void host.syncTick();
  void loyaltyUi.reload(host);
});

const zone = $derived(host?.state().settings?.timezone ?? "Asia/Jakarta");
const customer = $derived(cart.customer ?? null);
const balance = $derived(customer ? loyaltyUi.balanceOf(customer.id) : undefined);
const tier = $derived(tierOf(loyaltyUi.program, balance?.lifetime_points ?? 0));
const applied = $derived(appliedPromoIds(cart));
const appliedName = $derived(loyaltyUi.promos.find((p) => applied.includes(p.id))?.name ?? null);
// Reading the clock here is fine: the offer is recomputed whenever the cart changes.
const offer = $derived(bestOffer(loyaltyUi.promos, cart, new Date(), zone));

async function use(): Promise<void> {
  const discount = host?.discount;
  if (!offer || !discount || busy) return;
  busy = true;
  try {
    for (const d of offer.discounts) {
      const result = await discount.apply(d.line ? { line: d.line } : "order", {
        kind: d.kind,
        value: d.value,
        reason: promoReason(offer.promo_id),
      });
      if (!result.ok) {
        toast.error(m.failed);
        return;
      }
    }
  } finally {
    busy = false;
  }
}

function release(): void {
  const discount = host?.discount;
  if (!discount) return;
  if (cart.discount?.reason.startsWith(promoReason(""))) discount.remove("order");
  for (const l of cart.lines)
    if (l.status === "active" && l.discount?.reason.startsWith(promoReason("")))
      discount.remove({ line: l.id });
}
</script>

{#if customer && loyaltyUi.program}
  <p class="flex min-h-[28px] items-center gap-1.5 text-[13px] text-foreground-2" data-testid="loyalty-balance">
    <MedalIcon aria-hidden="true" class="size-4 shrink-0" />
    <span class="min-w-0 truncate">
      <span class="num font-medium text-foreground">{fill(m.points, { points: String(loyaltyUi.availableFor(customer.id)) })}</span>
      {#if tier}<span> · {fill(m.tier, { name: tier.name })}</span>{/if}
    </span>
  </p>
{/if}
{#if appliedName}
  <div class="flex min-h-[44px] items-center justify-between gap-2 rounded-lg border border-brand-soft-border bg-brand-soft px-3 text-[14px] text-brand-soft-text" data-testid="promo-applied">
    <span class="flex min-w-0 items-center gap-2"><TagIcon aria-hidden="true" class="size-5 shrink-0" /><span class="truncate">{fill(m.promoApplied, { name: appliedName })}</span></span>
    <Button variant="ghost" class="h-[44px] px-2 text-[14px]" onclick={release}>{m.release}</Button>
  </div>
{:else if offer}
  <div class="flex min-h-[44px] items-center justify-between gap-2 rounded-lg border border-dashed border-brand-soft-border px-3 text-[14px]" data-testid="promo-offer">
    <span class="flex min-w-0 items-center gap-2"><TagIcon aria-hidden="true" class="size-5 shrink-0 text-brand-soft-text" /><span class="truncate">{fill(m.promoOffer, { name: offer.name, amount: formatIDR(offer.amount) })}</span></span>
    <Button class="h-[44px] px-4 text-[14px]" disabled={busy} data-testid="promo-use" onclick={use}>{m.use}</Button>
  </div>
{/if}

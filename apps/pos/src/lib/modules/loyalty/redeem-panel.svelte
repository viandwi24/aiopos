<script lang="ts">
// Slot cashier.payment_panel: the customer's points as one button. "Pakai N poin" turns the most points that may be
// used (the balance this tablet knows, the owner's share limit) into an order discount (reason `modul:poin:N`); the
// paid order then queues `loyalty.redeem` with it (state.svelte.ts). Nothing shows without a customer, without points
// to use, or when the order already has an order discount.
import { redeemReason } from "@pos/contracts";
import { formatIDR } from "@pos/ui";
import { Button } from "@pos/ui/ui/button";
import CoinsIcon from "phosphor-svelte/lib/Coins";
import GiftIcon from "phosphor-svelte/lib/Gift";
import { fill } from "#lib";
import { toast } from "#lib/toast.svelte.js";
import { getModuleHost } from "../../cashier/module-host.svelte";
import { cartRedeem, cartRewardPoints, redeemLimit, rulesOf } from "./logic";
import { loyaltyMessages as m } from "./messages";
import { REWARD_PREFIX, type RewardRow, rewardReason } from "./rows";
import { loyaltyUi } from "./state.svelte";

const host = $derived(getModuleHost());
let busy = $state(false);

$effect(() => {
  if (!host) return;
  void host.syncTick();
  void loyaltyUi.reload(host);
});

const cart = $derived(host?.state().cart ?? null);
const customer = $derived(cart?.customer ?? null);
const rules = $derived(rulesOf(loyaltyUi.program));
const redeemed = $derived(cart ? cartRedeem(cart) : null);
const limit = $derived(cart && customer ? redeemLimit(cart, loyaltyUi.availableFor(customer.id), rules) : 0);
const blocked = $derived(Boolean(cart?.discount) && redeemed === null);

// Reward items (PAR-12): a free line made by a 100% line discount. Offered only when the member is on, the program
// has rewards and the points left (after what the cart already spends) cover one.
const rewards = $derived(loyaltyUi.program?.rewards ?? []);
const spare = $derived(
  customer && cart
    ? loyaltyUi.availableFor(customer.id) - (redeemed ?? 0) - cartRewardPoints(cart, rewards)
    : 0,
);
const offers = $derived(customer ? rewards.filter((r) => r.points_cost <= spare) : []);
const rewardLines = $derived(
  (cart?.lines ?? []).filter((l) => l.status === "active" && l.discount?.reason.startsWith(REWARD_PREFIX)),
);

async function takeReward(r: RewardRow): Promise<void> {
  if (!host?.add || !host.discount || busy) return;
  busy = true;
  try {
    // Always a line of its own, so units already paid for in the cart never turn free.
    const lineId = host.add(r.product_id, r.variant_id, 1000, { separate: true });
    if (!lineId) {
      toast.error(m.failed);
      return;
    }
    const result = await host.discount.apply(
      { line: lineId },
      { kind: "percent", value: 10000, reason: rewardReason(r.id) },
    );
    if (!result.ok) toast.error(m.failed);
  } finally {
    busy = false;
  }
}

async function use(): Promise<void> {
  if (!host?.discount || busy || limit < 1) return;
  busy = true;
  try {
    const result = await host.discount.apply("order", {
      kind: "amount",
      value: limit * rules.redeem_value,
      reason: redeemReason(limit),
    });
    if (!result.ok) toast.error(m.failed);
  } finally {
    busy = false;
  }
}
</script>

{#if customer && redeemed !== null}
  <div class="flex min-h-[48px] items-center justify-between gap-2 rounded-lg border border-brand-soft-border bg-brand-soft px-3 text-[14px] text-brand-soft-text" data-testid="redeem-applied">
    <span class="flex min-w-0 items-center gap-2"><CoinsIcon aria-hidden="true" class="size-5 shrink-0" /><span class="truncate">{fill(m.redeemApplied, { points: String(redeemed), amount: formatIDR(redeemed * rules.redeem_value) })}</span></span>
    <Button variant="ghost" class="h-[48px] px-2 text-[14px]" onclick={() => host?.discount?.remove("order")}>{m.redeemRemove}</Button>
  </div>
{:else if customer && limit > 0 && !blocked}
  <Button variant="outline" class="h-[56px] justify-between px-4 text-[15px]" disabled={busy} data-testid="redeem-use" onclick={use}>
    <span class="flex items-center gap-2"><CoinsIcon aria-hidden="true" class="size-5" />{fill(m.redeemUse, { points: String(limit) })}</span>
    <span class="num text-foreground-2">{formatIDR(limit * rules.redeem_value)}</span>
  </Button>
{/if}
{#each rewardLines as line (line.id)}
  <div class="flex min-h-[44px] items-center justify-between gap-2 rounded-lg border border-brand-soft-border bg-brand-soft px-3 text-[14px] text-brand-soft-text" data-testid="reward-applied">
    <span class="flex min-w-0 items-center gap-2"><GiftIcon aria-hidden="true" class="size-5 shrink-0" /><span class="truncate">{fill(m.rewardApplied, { name: rewards.find((r) => line.discount?.reason === rewardReason(r.id))?.name ?? line.product_name })}</span></span>
    <Button variant="ghost" class="h-[44px] px-2 text-[14px]" onclick={() => host?.discount?.remove({ line: line.id })}>{m.redeemRemove}</Button>
  </div>
{/each}
{#if customer && offers.length > 0}
  <div class="grid gap-1.5" data-testid="reward-offers">
    {#each offers as r (r.id)}
      <Button variant="outline" class="h-[48px] justify-start gap-2 px-4 text-[14px]" disabled={busy} data-testid="reward-use" onclick={() => takeReward(r)}>
        <GiftIcon aria-hidden="true" class="size-5" />{fill(m.rewardUse, { name: r.name, points: String(r.points_cost) })}
      </Button>
    {/each}
  </div>
{/if}

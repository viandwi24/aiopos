<script lang="ts">
// Aturan poin: four numbers with defaults already filled in, so the owner can leave this tab untouched.
import { Field, formatIDR } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { toast } from "@pos/ui/ui/sonner";
import { onMount } from "svelte";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import { type LoyaltyApi, loyaltyProblemText, type Settings } from "./api.js";
import { bpToPercent, parseScaled, parseWhole } from "./pure.js";

let { api, canManage, onproblem }: { api: LoyaltyApi; canManage: boolean; onproblem: (p: unknown) => void } =
  $props();
const s = messages.loyalty.settings;

let loaded = $state<Settings | null>(null);
let earnAmount = $state("");
let earnPoints = $state("");
let redeemValue = $state("");
let redeemMax = $state("");
let redeemMin = $state("");
let errors = $state<Record<string, string>>({});
let formError = $state<string | null>(null);
let busy = $state(false);

onMount(() => void load());

async function load() {
  const result = await api.settings();
  if (!result.ok) {
    onproblem(result.problem);
    return;
  }
  loaded = result.data;
  earnAmount = String(result.data.earn_amount);
  earnPoints = String(result.data.earn_points);
  redeemValue = String(result.data.redeem_value);
  redeemMax = bpToPercent(result.data.redeem_max_bp);
  redeemMin = String(result.data.redeem_min_points);
}

const example = $derived.by(() => {
  const a = parseWhole(earnAmount);
  const p = parseWhole(earnPoints);
  const v = parseWhole(redeemValue);
  if (!a || !p || !v) return null;
  return fill(s.example, { amount: formatIDR(a), points: p, value: formatIDR(p * v) });
});

async function submit(event: SubmitEvent) {
  event.preventDefault();
  if (busy) return;
  formError = null;
  const bad: Record<string, string> = {};
  const a = parseWhole(earnAmount);
  const p = parseWhole(earnPoints);
  const v = parseWhole(redeemValue);
  const mn = parseWhole(redeemMin);
  const mx = parseScaled(redeemMax, 2);
  if (!a || a < 1) bad.earnAmount = s.invalid;
  if (!p || p < 1) bad.earnPoints = s.invalid;
  if (!v || v < 1) bad.redeemValue = s.invalid;
  if (mn === null || mn < 1) bad.redeemMin = s.invalid;
  if (mx === null || mx < 1 || mx > 10000) bad.redeemMax = s.invalid;
  errors = bad;
  if (Object.keys(bad).length > 0 || !a || !p || !v || mn === null || mx === null) return;
  busy = true;
  const result = await api.saveSettings({
    earn_amount: a,
    earn_points: p,
    redeem_value: v,
    redeem_min_points: mn,
    redeem_max_bp: mx,
  });
  busy = false;
  if (!result.ok) {
    formError = loyaltyProblemText(result.problem);
    return;
  }
  loaded = result.data;
  toast.success(s.saved);
}
</script>

<form class="grid max-w-xl content-start gap-4" onsubmit={submit} novalidate data-testid="loyalty-settings">
  <p class="text-[14px] text-foreground-2">{s.earnLead}</p>
  {#if loaded?.is_default}
    <p class="text-[13px] text-muted-foreground" data-testid="loyalty-default">{s.isDefault}</p>
  {/if}
  {#if formError}
    <Alert variant="destructive" role="alert"><AlertDescription>{formError}</AlertDescription></Alert>
  {/if}
  <div class="grid gap-4 sm:grid-cols-2">
    <Field label={s.earnAmount} hint={s.earnAmountHint} error={errors.earnAmount} inputmode="numeric" autocomplete="off" disabled={!canManage} class="[&_input]:font-mono" bind:value={earnAmount} data-testid="loyalty-earn-amount" />
    <Field label={s.earnPoints} error={errors.earnPoints} inputmode="numeric" autocomplete="off" disabled={!canManage} class="[&_input]:font-mono" bind:value={earnPoints} data-testid="loyalty-earn-points" />
    <Field label={s.redeemValue} error={errors.redeemValue} inputmode="numeric" autocomplete="off" disabled={!canManage} class="[&_input]:font-mono" bind:value={redeemValue} data-testid="loyalty-redeem-value" />
    <Field label={s.redeemMax} hint={s.redeemMaxHint} error={errors.redeemMax} inputmode="decimal" autocomplete="off" disabled={!canManage} class="[&_input]:font-mono" bind:value={redeemMax} data-testid="loyalty-redeem-max" />
    <Field label={s.redeemMin} error={errors.redeemMin} inputmode="numeric" autocomplete="off" disabled={!canManage} class="[&_input]:font-mono" bind:value={redeemMin} data-testid="loyalty-redeem-min" />
  </div>
  {#if example}<p class="text-[13px] text-foreground-2">{example}</p>{/if}
  {#if canManage}
    <div><Button type="submit" disabled={busy} data-testid="loyalty-settings-save">{busy ? messages.common.saving : s.save}</Button></div>
  {/if}
</form>

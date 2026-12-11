<script lang="ts">
// One dynamic QRIS payment on screen (CORE-17, K-08): the amount, a button that asks the server for a bill, the QR
// code with a countdown and "Batal" while it waits, and the reason when it ended without money. Offline the button
// is off and says "Butuh internet". The flow (QrisFlow) decides everything; this only shows it. When the money is
// in, `oncaptured` gets the bill and the server's amount, and the sale takes it as a payment.
import { formatIDR } from "@pos/ui";
import { qrMatrix, qrPath } from "@pos/ui/print";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import CheckCircleIcon from "phosphor-svelte/lib/CheckCircle";
import { onDestroy } from "svelte";
import { fill, messages } from "#lib";
import { countdownText, type QrisCaptured, type QrisFlow, type QrisView } from "../qris";
import { playQrisSound } from "../qris-sound";
import type { PaymentMethod } from "../types";

const m = messages.kasir.qris;

interface Props {
  flow: QrisFlow;
  method: PaymentMethod;
  /** Rupiah of the bill to ask for. */
  amount: number;
  online: boolean;
  oncaptured: (c: QrisCaptured) => void;
  /** True while a bill is being made or waits, so the screen keeps the rest still. */
  onbusy?: (busy: boolean) => void;
}

let { flow, method, amount, online, oncaptured, onbusy }: Props = $props();

let view = $state.raw<QrisView>({ step: "idle" });
$effect(() => flow.subscribe((v) => (view = v)));
$effect(() => onbusy?.(view.step === "creating" || view.step === "pending"));
// The paid notice stays a moment, then the panel is ready for another bill (a mixed payment may have a rest).
$effect(() => {
  if (view.step !== "captured") return;
  playQrisSound(); // PAR-19: a short sound for the money coming in, unless this tablet switched it off
  const timer = setTimeout(() => flow.reset(), 1_500);
  return () => clearTimeout(timer);
});
// Leaving the screen with a bill still waiting cancels it; one that was paid is already on the sale.
onDestroy(() => {
  flow.reset();
  onbusy?.(false);
});

const matrix = $derived(view.step === "pending" ? qrMatrix(view.intent.qr_payload) : null);
const size = $derived(matrix ? matrix.length + 8 : 0);

function create(): void {
  void flow.start({ method_code: method.code, amount }, oncaptured);
}
</script>

<div class="grid content-start gap-3" data-testid="qris-panel">
  {#if view.step === "pending"}
    <div class="grid justify-items-center gap-3 rounded-lg border border-border bg-surface-sunken p-4">
      <span class="text-[13px] text-foreground-2">{m.amount}</span>
      <span class="num text-[30px] leading-none font-medium tracking-[-0.8px]" data-testid="qris-amount">{formatIDR(view.intent.amount)}</span>
      {#if view.qrExpired}
        <div class="grid w-full justify-items-center gap-2 rounded-md border border-dashed border-input bg-card p-4 text-center" data-testid="qris-qr-expired">
          <p class="text-[16px] font-medium">{m.qrExpired}</p>
          <p class="text-[14px] text-foreground-2">{m.qrExpiredBody}</p>
          {#if view.renew === "failed"}
            <p class="text-[14px] text-destructive-text" role="alert" data-testid="qris-renew-failed">{m.renewFailed}</p>
          {/if}
          <Button class="h-[48px] w-full" disabled={!online || view.renew === "busy"} data-testid="qris-renew" onclick={() => void flow.renew()}>{view.renew === "busy" ? m.renewing : m.renew}</Button>
        </div>
      {:else if matrix}
        <svg
          viewBox="0 0 {size} {size}"
          class="size-[240px] rounded-md bg-white text-black"
          role="img"
          aria-label={fill(m.qrLabel, { amount: formatIDR(view.intent.amount) })}
          shape-rendering="crispEdges"
          data-testid="qris-qr"
        ><path d={qrPath(matrix)} fill="currentColor" /></svg>
        <p class="text-center text-[14px] text-foreground-2">{m.scan}</p>
      {:else}
        <Alert variant="warning"><AlertDescription>{m.qrTooLong}</AlertDescription></Alert>
      {/if}
      <p class="flex items-baseline gap-2 text-[14px]" aria-live="off">
        <span class="text-foreground-2">{m.waiting}</span>
        {#if view.qrExpired}
          <span class="num font-medium" data-testid="qris-countdown">{fill(m.saleCountdown, { time: countdownText(view.secondsLeft) })}</span>
        {:else}
          <span class="num font-medium" data-testid="qris-countdown">{fill(m.countdown, { time: countdownText(view.qrSecondsLeft) })}</span>
        {/if}
      </p>
      <Button variant="outline" class="h-[48px] w-full" aria-label={m.cancelLabel} data-testid="qris-cancel" onclick={() => void flow.cancel()}>{m.cancel}</Button>
    </div>
  {:else if view.step === "captured"}
    <div class="flex items-center gap-2 rounded-lg border border-success-border bg-success-soft px-4 py-3 text-success-text" role="status" data-testid="qris-paid">
      <CheckCircleIcon aria-hidden="true" class="size-6" weight="fill" />
      <span class="text-[15px] font-medium">{fill(m.paid, { amount: formatIDR(view.amount) })}</span>
    </div>
  {:else}
    <div class="grid gap-1 rounded-lg border border-border bg-surface-sunken p-4">
      <span class="text-[13px] text-foreground-2">{m.amount}</span>
      <span class="num text-[28px] font-medium" data-testid="qris-amount">{formatIDR(amount)}</span>
    </div>
    {#if view.step === "failed"}
      <Alert variant="destructive" data-testid="qris-failed"><AlertDescription>{m.failures[view.reason]}</AlertDescription></Alert>
    {/if}
    {#if !online}
      <p class="text-[14px] text-foreground-2" data-testid="qris-offline">{m.offlineBody}</p>
    {/if}
    <Button
      class="h-[56px] justify-between px-4 text-[16px] font-semibold"
      disabled={!online || view.step === "creating" || amount <= 0}
      data-testid="qris-create"
      onclick={create}
    >
      <span>{!online ? m.offline : view.step === "creating" ? m.creating : view.step === "failed" ? m.retry : m.create}</span>
      <span class="num">{formatIDR(amount)}</span>
    </Button>
  {/if}
</div>

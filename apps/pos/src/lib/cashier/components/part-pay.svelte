<script lang="ts">
// One part payment of an open bill (CORE-15 rule 3): a fixed amount, a method of the business, for cash what was
// handed over (change from `settlePayments` in the engine), for others an optional reference.
import { digitsToAmount, formatIDR, SegmentedControl } from "@pos/ui";
import { Button } from "@pos/ui/ui/button";
import { fill, messages } from "#lib";
import { MAX_REFERENCE } from "../checkout";
import { CASH_METHOD, payable } from "../methods";
import type { QrisCaptured, QrisFlow } from "../qris";
import type { PaymentMethod } from "../types";
import QrisPanel from "./qris-panel.svelte";

const m = messages.kasir.split;

interface Props {
  amount: number;
  methods: PaymentMethod[];
  busy?: boolean;
  label: string;
  onpay: (method: PaymentMethod, tendered: number, reference: string) => void;
  /** Dynamic QRIS (CORE-17) as one of the part payments; without a flow QRIS is not offered here. */
  qris?: QrisFlow | null;
  online?: boolean;
  onqris?: (method: PaymentMethod, captured: QrisCaptured) => void;
}

let { amount, methods, busy = false, label, onpay, qris = null, online = true, onqris }: Props = $props();

let qrisBusy = $state(false);
const usable = $derived(methods.filter((x) => payable(x) || (x.kind === "qris" && qris !== null && online)));
let code = $state("cash");
let given = $state("");
let reference = $state("");

$effect(() => {
  void amount;
  given = "";
  reference = "";
});

const method = $derived(usable.find((x) => x.code === code) ?? usable[0] ?? CASH_METHOD);
const cash = $derived(method.kind === "cash");
const tendered = $derived(cash ? (given === "" ? amount : digitsToAmount(given)) : amount);
const isQris = $derived(method.kind === "qris" && qris !== null);
const options = $derived(
  usable.map((x) => ({ value: x.code, label: x.name, disabled: qrisBusy && x.code !== method.code })),
);
</script>

<div class="grid gap-3 rounded-lg border border-border bg-surface-sunken p-3" data-testid="part-pay">
  {#if options.length > 1}
    <SegmentedControl class="flex-wrap" {options} value={method.code} label={m.method} testid="part-method" onchange={(v) => (code = v)} />
  {/if}
  {#if isQris && qris}
    <QrisPanel flow={qris} {method} {amount} {online} oncaptured={(c) => onqris?.(method, c)} onbusy={(b) => (qrisBusy = b)} />
  {:else if cash}
    <label class="grid gap-1.5">
      <span class="text-[13px] font-medium">{m.cashGiven}</span>
      <input
        inputmode="numeric"
        class="num h-[48px] rounded-md border border-input bg-card px-3 text-[15px] focus-visible:border-ring focus-visible:outline-2 focus-visible:outline-ring"
        placeholder={`${m.exact} ${formatIDR(amount)}`}
        data-no-scan
        data-testid="part-given"
        value={given}
        oninput={(e) => (given = e.currentTarget.value.replace(/\D/g, "").slice(0, 12))}
      />
    </label>
    {#if tendered > amount}
      <p class="num text-[13px] text-foreground-2">{fill(m.change, { amount: formatIDR(tendered - amount) })}</p>
    {/if}
  {:else}
    <label class="grid gap-1.5">
      <span class="text-[13px] font-medium">{m.reference}</span>
      <input class="h-[48px] rounded-md border border-input bg-card px-3 text-[15px]" maxlength={MAX_REFERENCE} data-no-scan bind:value={reference} />
    </label>
  {/if}
  {#if !isQris}
    <Button class="h-[52px] text-[16px] font-semibold" disabled={busy || tendered < amount} data-testid="part-pay-confirm" onclick={() => onpay(method, tendered, reference)}>
      {label}
    </Button>
  {/if}
</div>

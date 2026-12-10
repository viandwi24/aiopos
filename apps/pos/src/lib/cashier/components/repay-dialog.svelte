<script lang="ts" module>
export type RepayAnswer =
  | { ok: true; amount: number; change: number; left: number; printed: boolean }
  | { ok: false; reason: string };
</script>

<script lang="ts">
// "Bayar kasbon" (US-112, flows F7 steps 4-5): part or all of a customer's open kasbon, cash with change (into the
// shift open now) or another method with a reference. The engine splits the money over the kasbon, oldest due
// first, and the slip prints with the kasbon left. Works offline.
import { AmountPad, digitsToAmount, formatIDR, SegmentedControl } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import * as Dialog from "@pos/ui/ui/dialog";
import CheckCircleIcon from "phosphor-svelte/lib/CheckCircle";
import { untrack } from "svelte";
import { fill, messages } from "#lib";
import { MAX_REFERENCE } from "../checkout";
import type { Customer, Kasbon, RepayInput } from "../customers";
import { CASH_METHOD, payable } from "../methods";
import type { PaymentMethod } from "../types";

const m = messages.kasir.repay;

interface Props {
  customer: Customer | null;
  /** The customer's open kasbon, oldest due first. */
  kasbon: Kasbon[];
  methods: PaymentMethod[];
  onrepay: (input: RepayInput) => Promise<RepayAnswer>;
  onclose: () => void;
}

let { customer, kasbon, methods, onrepay, onclose }: Props = $props();

const usable = $derived(methods.filter(payable));
const total = $derived(kasbon.reduce((s, k) => s + k.outstanding, 0));
let digits = $state("");
let given = $state("");
let reference = $state("");
let code = $state("cash");
let busy = $state(false);
let error = $state<string | null>(null);
let done = $state<Extract<RepayAnswer, { ok: true }> | null>(null);

// Starts over for another customer only (the list is read again after the repayment; the result stays).
const customerId = $derived(customer?.id ?? null);
$effect(() => {
  if (!customerId) return;
  untrack(() => {
    digits = "";
    given = "";
    reference = "";
    error = null;
    done = null;
    code = (usable.find((x) => x.kind === "cash") ?? usable[0] ?? CASH_METHOD).code;
  });
});

const method = $derived(usable.find((x) => x.code === code) ?? usable[0] ?? CASH_METHOD);
const cash = $derived(method.kind === "cash");
const amount = $derived(digits === "" ? total : digitsToAmount(digits));
const tendered = $derived(cash ? (given === "" ? amount : digitsToAmount(given)) : amount);

async function submit() {
  if (!customer || busy) return;
  busy = true;
  error = null;
  const r = await onrepay({
    customerId: customer.id,
    amount,
    method_code: method.code,
    method_name: method.name,
    kind: cash ? "cash" : "manual",
    tendered,
    reference,
  });
  busy = false;
  if (r.ok) done = r;
  else error = m.problems[r.reason] ?? m.problems.failed;
}
</script>

<Dialog.Root open={customer !== null} onOpenChange={(o) => !o && !busy && onclose()}>
  <Dialog.Content class="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-[720px]" data-testid="repay-dialog">
    {#if customer && done}
      <Dialog.Header>
        <div class="flex items-center gap-2 text-success-text">
          <CheckCircleIcon aria-hidden="true" class="size-7" weight="fill" />
          <Dialog.Title class="text-[20px]">{fill(m.done, { amount: formatIDR(done.amount) })}</Dialog.Title>
        </div>
        <Dialog.Description>{customer.name}</Dialog.Description>
      </Dialog.Header>
      <dl class="grid gap-1.5 text-[15px]">
        {#if done.change > 0}
          <div class="flex justify-between"><dt class="text-foreground-2">{messages.kasir.paid.change}</dt><dd class="num text-[22px] font-semibold" data-testid="repay-change">{formatIDR(done.change)}</dd></div>
        {/if}
        <div class="flex justify-between"><dt class="text-foreground-2">{messages.kasir.kasbon.total}</dt><dd class="num font-medium" data-testid="repay-left">{done.left > 0 ? formatIDR(done.left) : m.paidOff}</dd></div>
      </dl>
      {#if !done.printed}<Alert variant="warning"><AlertDescription>{m.printFailed}</AlertDescription></Alert>{/if}
      <Button class="h-[56px] w-full text-[17px] font-semibold" data-testid="repay-finish" onclick={onclose}>{m.finish}</Button>
    {:else if customer}
      <Dialog.Header>
        <Dialog.Title>{fill(m.title, { name: customer.name })}</Dialog.Title>
        <Dialog.Description>{m.lead}</Dialog.Description>
      </Dialog.Header>
      {#if usable.length > 1}
        <SegmentedControl class="w-full flex-wrap [&>button]:flex-1" options={usable.map((x) => ({ value: x.code, label: x.name }))} value={method.code} label={m.method} testid="repay-method" onchange={(v) => (code = v)} />
      {/if}
      <div class="grid gap-5 sm:grid-cols-[1fr_320px]">
        <div class="grid content-start gap-3">
          <div class="grid gap-1 rounded-lg border border-border bg-surface-sunken p-4">
            <span class="text-[13px] text-foreground-2">{messages.kasir.kasbon.total}</span>
            <span class="num text-[18px]">{formatIDR(total)}</span>
            <span class="mt-2 text-[13px] text-foreground-2">{m.amount}</span>
            <span class="num text-[28px] font-medium" data-testid="repay-amount">{formatIDR(amount)}</span>
            {#if digits !== ""}
              <Button variant="ghost" class="h-[44px] justify-self-start px-2 text-[14px]" onclick={() => (digits = "")}>{m.payAll}</Button>
            {/if}
          </div>
          {#if cash}
            <label class="grid gap-1.5">
              <span class="text-[13px] font-medium">{m.cashGiven}</span>
              <input
                inputmode="numeric"
                class="num h-[48px] rounded-md border border-input bg-card px-3 text-[15px] focus-visible:border-ring focus-visible:outline-2 focus-visible:outline-ring"
                placeholder={formatIDR(amount)}
                data-no-scan
                data-testid="repay-given"
                value={given}
                oninput={(e) => (given = e.currentTarget.value.replace(/\D/g, "").slice(0, 12))}
              />
            </label>
            {#if tendered > amount}<p class="num text-[14px] text-foreground-2">{fill(m.change, { amount: formatIDR(tendered - amount) })}</p>{/if}
          {:else}
            <label class="grid gap-1.5">
              <span class="text-[13px] font-medium">{m.reference}</span>
              <input class="h-[48px] rounded-md border border-input bg-card px-3 text-[15px]" maxlength={MAX_REFERENCE} data-no-scan bind:value={reference} />
            </label>
          {/if}
          {#if error}<Alert variant="destructive" data-testid="repay-error"><AlertDescription>{error}</AlertDescription></Alert>{/if}
          <Button class="h-[56px] justify-between px-4 text-[16px] font-semibold" disabled={busy || amount <= 0 || amount > total} data-testid="repay-confirm" onclick={submit}>
            <span>{m.confirm}</span><span class="num">{formatIDR(amount)}</span>
          </Button>
        </div>
        <AmountPad label={m.amount} bind:value={digits} disabled={busy} showSubmit={false} amountTestId="repay-pad" />
      </div>
      <Dialog.Footer>
        <Button variant="outline" class="h-[48px]" disabled={busy} onclick={onclose}>{m.cancel}</Button>
      </Dialog.Footer>
    {/if}
  </Dialog.Content>
</Dialog.Root>

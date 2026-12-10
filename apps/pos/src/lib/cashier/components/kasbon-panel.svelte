<script lang="ts">
// Kasbon on the tender screen (CORE-20 rules 1 and 4, flows F7 steps 1-2): the customer (or a button to choose
// one), their open kasbon and limit, the due date (seven days by default), the amount (the rest of the bill, or
// less for a mixed payment). Over the limit the screen says a supervisor PIN follows; the page asks for it.
import { AmountPad, digitsToAmount, formatIDR } from "@pos/ui";
import { Button } from "@pos/ui/ui/button";
import UserIcon from "phosphor-svelte/lib/User";
import { messages } from "#lib";
import type { CartCustomer } from "../types";

const m = messages.kasir.kasbon;

interface Props {
  remaining: number;
  customer: CartCustomer | null | undefined;
  /** Open kasbon of the customer before this one. */
  outstanding: number;
  /** null = no limit. */
  limit: number | null;
  /** YYYY-MM-DD the date field starts with, and the earliest it allows. */
  defaultDue: string;
  today: string;
  maxDue: string;
  busy: boolean;
  onpickcustomer: () => void;
  onpay: (amount: number, due: string, partial: boolean) => void;
}

let {
  remaining,
  customer,
  outstanding,
  limit,
  defaultDue,
  today,
  maxDue,
  busy,
  onpickcustomer,
  onpay,
}: Props = $props();

let digits = $state("");
let due = $state("");

$effect(() => {
  due = defaultDue;
  digits = "";
});

const amount = $derived(digits === "" ? remaining : digitsToAmount(digits));
const over = $derived(limit !== null && outstanding + amount > limit);
</script>

<div class="grid gap-5 sm:grid-cols-[1fr_320px]" data-testid="kasbon-panel">
  <div class="grid content-start gap-3">
    {#if customer}
      <button type="button" class="flex min-h-[48px] items-center justify-between gap-2 rounded-lg border border-border px-3 text-start text-[15px] font-medium focus-visible:outline-2 focus-visible:outline-ring" onclick={onpickcustomer} data-testid="kasbon-customer">
        <span class="flex items-center gap-2"><UserIcon aria-hidden="true" class="size-5" />{customer.name}</span>
        <span class="text-[13px] font-normal text-foreground-2">{messages.kasir.customers.change}</span>
      </button>
      <dl class="grid grid-cols-2 gap-2 text-[14px]">
        <div><dt class="text-foreground-2">{m.total}</dt><dd class="num font-medium" data-testid="kasbon-outstanding">{formatIDR(outstanding)}</dd></div>
        <div><dt class="text-foreground-2">{m.limit}</dt><dd class="num">{limit === null ? m.noLimit : formatIDR(limit)}</dd></div>
      </dl>
    {:else}
      <p class="text-[14px] text-foreground-2">{m.needCustomer}</p>
      <Button class="h-[48px]" data-testid="kasbon-pick" onclick={onpickcustomer}><UserIcon aria-hidden="true" class="size-5" />{m.pickCustomer}</Button>
    {/if}
    <label class="grid gap-1.5">
      <span class="text-[13px] font-medium">{m.dueDate}</span>
      <input type="date" class="num h-[48px] rounded-md border border-input bg-card px-3 text-[15px] focus-visible:border-ring focus-visible:outline-2 focus-visible:outline-ring" min={today} max={maxDue} data-no-scan data-testid="kasbon-due" bind:value={due} />
      <span class="text-[12px] text-foreground-2">{m.dueHint}</span>
    </label>
    <div class="grid gap-1 rounded-lg border border-border bg-surface-sunken p-4">
      <span class="text-[13px] text-foreground-2">{m.amount}</span>
      <span class="num text-[28px] font-medium" data-testid="kasbon-amount">{formatIDR(amount)}</span>
      {#if digits !== ""}
        <Button variant="ghost" class="h-[44px] justify-self-start px-2 text-[14px]" onclick={() => (digits = "")}>{messages.kasir.pay.payFull}</Button>
      {/if}
    </div>
    {#if customer && over}<p class="text-[14px] font-medium text-warning-text" role="status" data-testid="kasbon-over">{m.overLimit}</p>{/if}
    <Button
      class="h-[56px] justify-between px-4 text-[16px] font-semibold"
      disabled={busy || !customer || amount <= 0 || amount > remaining || due === ""}
      data-testid="kasbon-confirm"
      onclick={() => onpay(amount, due, amount < remaining)}
    >
      <span>{amount < remaining ? m.partial : m.confirm}</span><span class="num">{formatIDR(amount)}</span>
    </Button>
  </div>
  <AmountPad label={m.amount} bind:value={digits} disabled={busy} showSubmit={false} amountTestId="kasbon-pad" />
</div>

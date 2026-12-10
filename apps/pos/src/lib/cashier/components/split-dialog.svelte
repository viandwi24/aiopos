<script lang="ts">
// Split bill (CORE-15, K-11) for the open bill on screen. Per item: units go to parts, previewed with `splitItems`
// (each part's total, adding up to the bill exactly), then `order.split`. Equal and free amount: part payments of
// this bill (`order.add_payment`); the part that pays the rest goes to the normal "Bayar" screen.
import { formatIDR, QtyStepper, SegmentedControl } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import * as Dialog from "@pos/ui/ui/dialog";
import CheckCircleIcon from "phosphor-svelte/lib/CheckCircle";
import { untrack } from "svelte";
import { fill, messages } from "#lib";
import { activeLines, amountDue, formatQty } from "../cart";
import type { PartResult, SplitResult } from "../engine-bills";
import type { QrisCaptured, QrisFlow } from "../qris";
import { type Assignment, assign, equalParts, MAX_PARTS, MIN_PARTS, openSplit, previewSplit } from "../split";
import type { Cart, PaymentMethod } from "../types";
import PartPay from "./part-pay.svelte";

const m = messages.kasir.split;

interface Props {
  open: boolean;
  cart: Cart;
  methods: PaymentMethod[];
  /** Unsent edits on the bill: per item waits until they are saved. */
  dirty: boolean;
  onsplit: (a: Assignment, n: number) => Promise<SplitResult>;
  onpart: (method: PaymentMethod, amount: number, tendered: number, reference: string) => Promise<PartResult>;
  /** Dynamic QRIS (CORE-17) as a part payment: the flow, the internet, and the paid bill. */
  qris?: QrisFlow | null;
  online?: boolean;
  onqris?: (method: PaymentMethod, captured: QrisCaptured) => Promise<PartResult>;
  /** The rest is paid on the normal payment screen. */
  onpayrest: () => void;
  onclose: () => void;
}

let {
  open,
  cart,
  methods,
  dirty,
  onsplit,
  onpart,
  qris = null,
  online = true,
  onqris,
  onpayrest,
  onclose,
}: Props = $props();

type Mode = "items" | "equal" | "amount";
let mode = $state<Mode>("items");
let n = $state(2);
let a = $state<Assignment>({});
let equalBase = $state(0);
let paidParts = $state(0);
let amountText = $state("");
let busy = $state(false);
let error = $state<string | null>(null);

// Resets only when the dialog opens. Reading `cart` inside the effect would re-run it after every part payment
// (the cart changes), which flipped the mode to "equal" and re-split what is left, so "Bagian 2" showed half of it.
$effect(() => {
  if (!open) return;
  untrack(() => {
    const start = openSplit(cart);
    mode = start.mode;
    n = start.n;
    a = start.a;
    equalBase = start.equalBase;
    paidParts = start.paidParts;
    amountText = "";
    error = null;
  });
});

const lines = $derived(activeLines(cart));
const due = $derived(amountDue(cart));
const preview = $derived(mode === "items" ? previewSplit(cart, a, n) : null);
const parts = $derived(mode === "equal" ? equalParts(equalBase, n) : []);
const nextPart = $derived(parts[paidParts] ?? 0);
const amount = $derived(Number(amountText.replace(/\D/g, "").slice(0, 12) || "0"));
const modes = $derived((["items", "equal", "amount"] as const).map((v) => ({ value: v, label: m.modes[v] })));
const problem = $derived(
  mode !== "items"
    ? null
    : dirty
      ? m.problems.unsaved
      : preview?.problem
        ? (m.problems[preview.problem] ?? preview.problem)
        : null,
);

function cycle(lineId: string, unit: number): void {
  const now = a[lineId]?.[unit] ?? 0;
  a = assign(a, lineId, unit, (now + 1) % n);
}

function setParts(next: number): void {
  n = Math.min(Math.max(next, MIN_PARTS), MAX_PARTS);
  a = Object.fromEntries(Object.entries(a).map(([k, v]) => [k, v.map((p) => (p >= n ? 0 : p))]));
  if (mode === "equal") {
    equalBase = due;
    paidParts = 0;
  }
}

async function split(): Promise<void> {
  if (busy) return;
  busy = true;
  error = null;
  try {
    const r = await onsplit(a, n);
    if (r === "ok") onclose();
    else error = m.problems[r] ?? m.problems.failed;
  } finally {
    busy = false;
  }
}

function payPart(method: PaymentMethod, value: number, tendered: number, reference: string): Promise<void> {
  return settle(() => onpart(method, value, tendered, reference));
}

/** A paid QRIS bill as the part payment: its amount is the server's `captured_amount`. */
function payQris(method: PaymentMethod, c: QrisCaptured): Promise<void> {
  return settle(() => onqris?.(method, c) ?? Promise.resolve("failed" as const));
}

async function settle(call: () => Promise<PartResult>): Promise<void> {
  if (busy) return;
  busy = true;
  error = null;
  try {
    const r = await call();
    if (r === "ok") {
      if (mode === "equal") paidParts += 1;
      else amountText = "";
    } else if (r === "use_pay") {
      onclose();
      onpayrest();
    } else error = m.problems[r] ?? m.problems.failed;
  } finally {
    busy = false;
  }
}
</script>

<Dialog.Root {open} onOpenChange={(o) => !o && onclose()}>
  <Dialog.Content showCloseButton={false} class="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-[720px]" data-testid="split-dialog">
    {#if open}
      <Dialog.Header>
        <Dialog.Title>{fill(m.title, { name: cart.open?.label ?? "" })}</Dialog.Title>
        <Dialog.Description class="num">{messages.kasir.bills.due}: {formatIDR(due)}</Dialog.Description>
      </Dialog.Header>
      <div class="flex flex-wrap items-center justify-between gap-3">
        <SegmentedControl options={modes} value={mode} label={m.title} testid="split-mode" onchange={(v) => ((mode = v), (error = null))} />
        {#if mode !== "amount"}
          <div class="flex items-center gap-2">
            <span class="text-[13px] text-foreground-2">{m.parts}</span>
            <QtyStepper value={String(n)} onless={() => setParts(n - 1)} onmore={() => setParts(n + 1)} valueTestId="split-parts" />
          </div>
        {/if}
      </div>

      {#if mode === "items"}
        <p class="text-[13px] text-foreground-2">{m.tapHint}</p>
        <ul class="grid gap-2" data-testid="split-lines">
          {#each lines as l (l.id)}
            <li class="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border px-3 py-2">
              <span class="text-[14px]">{l.product_name} <span class="num text-foreground-2">× {formatQty(l.qty_milli)}</span></span>
              <span class="flex flex-wrap gap-1">
                {#each a[l.id] ?? [] as part, unit (unit)}
                  <button type="button" class="num size-[48px] rounded-md border border-border bg-card text-[14px] font-semibold hover:bg-accent focus-visible:outline-2 focus-visible:outline-ring" aria-label={fill(m.part, { number: part + 1 })} data-testid="split-unit" onclick={() => cycle(l.id, unit)}>{part + 1}</button>
                {/each}
              </span>
            </li>
          {/each}
        </ul>
        {#if preview && preview.problem === "" && !dirty}
          <ul class="grid gap-1 rounded-lg bg-surface-sunken p-3 text-[14px]" data-testid="split-preview">
            {#each preview.children as child, i (i)}
              <li class="flex justify-between"><span>{fill(m.part, { number: i + 1 })}</span><span class="num font-semibold">{formatIDR(child.result.total)}</span></li>
            {/each}
          </ul>
        {/if}
        <p class="text-[12px] text-muted-foreground">{m.childHint}</p>
      {:else if mode === "equal"}
        <p class="text-[13px] text-foreground-2">{m.equalHint}</p>
        <ul class="grid gap-1 rounded-lg bg-surface-sunken p-3 text-[14px]" data-testid="split-equal">
          {#each parts as part, i (i)}
            <li class="flex items-center justify-between gap-2">
              <span>{fill(m.part, { number: i + 1 })}</span>
              <span class="num flex items-center gap-2 font-semibold">{formatIDR(part)}{#if i < paidParts}<CheckCircleIcon aria-label={m.paidMark} class="size-5 text-success-text" weight="fill" />{/if}</span>
            </li>
          {/each}
        </ul>
        {#if paidParts < parts.length - 1}
          <PartPay amount={nextPart} {methods} {busy} label={fill(m.pay, { amount: formatIDR(nextPart) })} onpay={(meth, tendered, ref) => payPart(meth, nextPart, tendered, ref)} {qris} {online} onqris={payQris} />
        {:else}
          <Button class="h-[52px] text-[16px] font-semibold" data-testid="split-pay-rest" onclick={() => (onclose(), onpayrest())}>{fill(m.payRest, { amount: formatIDR(due) })}</Button>
        {/if}
      {:else}
        <p class="text-[13px] text-foreground-2">{m.amountHint}</p>
        <label class="grid gap-1.5">
          <span class="text-[13px] font-medium">{m.amountField}</span>
          <input inputmode="numeric" class="num h-[48px] rounded-md border border-input bg-card px-3 text-[15px]" data-no-scan data-testid="split-amount" bind:value={amountText} />
        </label>
        {#if amount > 0}
          <PartPay {amount} {methods} {busy} label={fill(m.pay, { amount: formatIDR(amount) })} onpay={(meth, tendered, ref) => payPart(meth, amount, tendered, ref)} {qris} {online} onqris={payQris} />
        {/if}
      {/if}

      {#if problem || error}
        <Alert variant="destructive" role="alert"><AlertDescription data-testid="split-error">{error ?? problem}</AlertDescription></Alert>
      {/if}
      <Dialog.Footer class="gap-2">
        <Button variant="outline" class="h-[48px]" disabled={busy} onclick={onclose}>{m.close}</Button>
        {#if mode === "items"}
          <Button class="h-[48px]" disabled={busy || problem !== null} data-testid="split-confirm" onclick={split}>{fill(m.confirm, { count: n })}</Button>
        {/if}
      </Dialog.Footer>
    {/if}
  </Dialog.Content>
</Dialog.Root>

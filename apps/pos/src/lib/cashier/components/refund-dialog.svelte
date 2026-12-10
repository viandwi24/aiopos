<script lang="ts">
// Refund (CORE-24, K-13) of a paid order from the history detail: lines and quantities, back to stock or not, the
// reason, where the money goes (default: the original methods in proportion, `splitRefund`; or all cash, which needs
// the open shift). Amounts only from `refundOrder`. The caller asks a supervisor and prints the "REFUND" slip.
import { formatIDR, QtyStepper, SegmentedControl } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import * as Dialog from "@pos/ui/ui/dialog";
import { fill, messages } from "#lib";
import { formatQty } from "../cart";
import type { RefundAnswer, RefundInput } from "../engine-refund";
import {
  checkRefund,
  computeRefund,
  defaultRefundOut,
  MAX_REFUND_NOTE,
  type RefundBasis,
  type RefundOut,
  type RefundReason,
  refundable,
} from "../refund";
import type { PaymentMethod } from "../types";

const m = messages.kasir.refund;

interface Props {
  open: boolean;
  orderId: string | null;
  number: string;
  /** Shift open on this device (cash goes out of it). */
  shiftId: string | null;
  /** The business's cash method, for "all cash". */
  cash: PaymentMethod;
  load: (orderId: string) => Promise<RefundBasis | null>;
  onrefund: (input: RefundInput) => Promise<RefundAnswer>;
  onclose: () => void;
}

let { open, orderId, number, shiftId, cash, load, onrefund, onclose }: Props = $props();

let basis = $state<RefundBasis | null>(null);
let qty = $state<Record<string, number>>({});
let reason = $state<RefundReason>("returned");
let note = $state("");
let restock = $state(true);
let outMode = $state<"original" | "cash">("original");
let busy = $state(false);
let error = $state<string | null>(null);

$effect(() => {
  if (!open || !orderId) return;
  basis = null;
  qty = {};
  reason = "returned";
  note = "";
  restock = true;
  outMode = "original";
  error = null;
  load(orderId).then(
    (b) => (basis = b),
    () => (basis = null),
  );
});

const result = $derived(basis ? computeRefund(basis, qty) : null);
const total = $derived(result?.total ?? 0);
const out = $derived<RefundOut[]>(
  !basis || total <= 0
    ? []
    : outMode === "cash"
      ? [{ method_code: cash.code, method_name: cash.name, kind: "cash", amount: total }]
      : defaultRefundOut(total, basis.payments),
);
const problem = $derived(
  basis
    ? checkRefund({ id: "", basis, qty, reason, note, restock, out, shift_id: shiftId, created_at: "" })
    : null,
);
const left = $derived(basis ? basis.lines.some((l) => refundable(l) > 0) : false);
const hasQris = $derived(basis?.payments.some((p) => p.method_code.toLowerCase().includes("qris")) ?? false);
const reasons = (["returned", "wrong_order", "overpaid", "other"] as const).map((r) => ({
  value: r,
  label: m.reasons[r],
}));
const outModes = [
  { value: "original" as const, label: m.original },
  { value: "cash" as const, label: m.allCash },
];

function step(id: string, delta: number, max: number): void {
  const now = qty[id] ?? 0;
  // A weighed line goes back whole or not at all.
  const next = max % 1000 !== 0 ? (delta > 0 ? max : 0) : Math.min(Math.max(now + delta, 0), max);
  qty = { ...qty, [id]: next };
}

function all(): void {
  if (!basis) return;
  qty = Object.fromEntries(basis.lines.map((l) => [l.id, refundable(l)]));
}

async function submit(): Promise<void> {
  if (busy || !orderId || problem) return;
  busy = true;
  error = null;
  try {
    const r = await onrefund({ orderId, qty, reason, note, restock, out });
    if (r.ok) onclose();
    else if (r.reason !== "needs_approval") error = m.problems[r.reason] ?? m.problems.failed;
  } finally {
    busy = false;
  }
}
</script>

<Dialog.Root {open} onOpenChange={(o) => !o && onclose()}>
  <Dialog.Content showCloseButton={false} class="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-[640px]" data-testid="refund-dialog">
    {#if open}
      <Dialog.Header>
        <Dialog.Title class="num">{fill(m.title, { number })}</Dialog.Title>
        <Dialog.Description>{m.lead}</Dialog.Description>
      </Dialog.Header>
      {#if !basis}
        <p class="text-[14px] text-foreground-2" role="status">{messages.kasir.history.loading}</p>
      {:else if !left}
        <Alert><AlertDescription data-testid="refund-nothing-left">{m.nothingLeft}</AlertDescription></Alert>
      {:else}
        <div class="flex justify-end"><Button variant="ghost" class="h-[44px]" onclick={all} data-testid="refund-all">{messages.kasir.categories.all}</Button></div>
        <ul class="grid rounded-lg border border-border" data-testid="refund-lines">
          {#each basis.lines as l (l.id)}
            {@const max = refundable(l)}
            <li class="flex items-center justify-between gap-3 border-b border-border-2 px-3 py-2 last:border-b-0">
              <span class="grid gap-0.5">
                <span class="text-[14px]">{l.name}</span>
                <span class="num text-[12px] text-foreground-2">{fill(m.sold, { qty: formatQty(l.qty_milli) })}{#if l.refunded_milli > 0} · {fill(m.refunded, { qty: formatQty(l.refunded_milli) })}{/if}</span>
              </span>
              <QtyStepper value={formatQty(qty[l.id] ?? 0)} disabled={max === 0} onless={() => step(l.id, -1000, max)} onmore={() => step(l.id, 1000, max)} valueTestId="refund-qty" />
            </li>
          {/each}
        </ul>
        <label class="flex min-h-[48px] items-center gap-3 text-[14px]">
          <input type="checkbox" class="size-5" bind:checked={restock} data-testid="refund-restock" />
          <span>{m.restock} <span class="text-foreground-2">· {m.restockHint}</span></span>
        </label>
        <div class="grid gap-1.5">
          <span class="text-[13px] font-medium">{m.reason}</span>
          <SegmentedControl class="flex-wrap" options={reasons} value={reason} label={m.reason} testid="refund-reason" onchange={(v) => (reason = v)} />
          <input type="text" class="h-[48px] rounded-md border border-input bg-card px-3 text-[15px]" placeholder={m.notePlaceholder} aria-label={m.note} maxlength={MAX_REFUND_NOTE} data-no-scan bind:value={note} />
        </div>
        <div class="grid gap-1.5">
          <span class="text-[13px] font-medium">{m.methods}</span>
          <SegmentedControl options={outModes} value={outMode} label={m.methods} testid="refund-out" onchange={(v) => (outMode = v)} />
          <p class="text-[12px] text-foreground-2">{m.defaultHint}</p>
          {#if hasQris}<Alert variant="warning"><AlertDescription>{m.qrisManual}</AlertDescription></Alert>{/if}
          {#each out as o (o.method_code)}
            <p class="flex justify-between text-[14px]" data-testid="refund-out-row"><span>{o.method_name}</span><span class="num">{formatIDR(o.amount)}</span></p>
          {/each}
        </div>
        <p class="flex items-baseline justify-between border-t border-dashed border-input pt-2">
          <span class="text-[15px] font-semibold">{m.total}</span>
          <span class="num text-[22px] font-semibold" data-testid="refund-total">{formatIDR(total)}</span>
        </p>
        {#if (problem && problem !== "nothing") || error}
          <Alert variant="destructive" role="alert"><AlertDescription data-testid="refund-error">{error ?? (problem ? m.problems[problem] : "")}</AlertDescription></Alert>
        {/if}
      {/if}
      <Dialog.Footer class="gap-2">
        <Button variant="outline" class="h-[48px]" disabled={busy} onclick={onclose}>{m.cancel}</Button>
        {#if basis && left}
          <Button variant="destructive" class="h-[48px]" disabled={busy || problem !== null} data-testid="refund-confirm" onclick={submit}>{fill(m.confirm, { amount: formatIDR(total) })}</Button>
        {/if}
      </Dialog.Footer>
    {/if}
  </Dialog.Content>
</Dialog.Root>

<script lang="ts" module>
import type { CartCustomer } from "../types";

/** What the kasbon panel of the tender screen shows (CORE-20). */
export interface KasbonView {
  customer: CartCustomer | null | undefined;
  outstanding: number;
  limit: number | null;
  defaultDue: string;
  today: string;
  maxDue: string;
}
</script>

<script lang="ts">
// The payment flow (K-07, K-09): opening cash when no shift is open, then the payments (methods of the business:
// cash with Uang pas, quick notes or the numpad; card, transfer and the owner's own methods with an amount and an
// optional reference), several of them for a mixed payment (CORE-19), then "paid" with the change large, print
// status and the receipt as it prints. The remaining amount and the change come from `settlePayments` (twin of
// money.Settle); only cash gives change. Extension points (extensions.ts): payment_panel and after_payment slots.
import { settlePayments } from "@pos/contracts";
import { AmountPad, digitsToAmount, formatIDR, Numpad, ReceiptPreview, SegmentedControl } from "@pos/ui";
import { Slot } from "@pos/ui/modules";
import type { ReceiptData } from "@pos/ui/print";
import { Alert, AlertDescription, AlertTitle } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import * as Dialog from "@pos/ui/ui/dialog";
import CheckCircleIcon from "phosphor-svelte/lib/CheckCircle";
import XIcon from "phosphor-svelte/lib/X";
import { fill, messages } from "#lib";
import { MAX_REFERENCE } from "../checkout";
import type { PayState } from "../engine";
import { CASH_METHOD, payable } from "../methods";
import { quickAmounts } from "../payment";
import type { QrisCaptured, QrisFlow } from "../qris";
import type { OrderPrint } from "../print/printing";
import type { PaymentMethod } from "../types";
import KasbonPanel from "./kasbon-panel.svelte";
import QrisPanel from "./qris-panel.svelte";
import ReceiptShare from "./receipt-share.svelte";

const m = messages.kasir;

interface Props {
  pay: PayState;
  total: number;
  onopenshift: (openingCash: number) => void;
  /** One payment: the whole rest, or with `partial` a part of a mixed payment. */
  onpay: (method: PaymentMethod, amount: number, options: { partial?: boolean; reference?: string }) => void;
  onremovetender?: (id: string) => void;
  onclose: () => void;
  /** Printing of the paid order, while the "paid" screen is open. */
  print?: OrderPrint | null;
  onretryprint?: (jobId: string) => void;
  onprintnow?: (orderId: string) => void;
  oncopy?: (orderId: string) => void;
  /** The paid receipt as it is printed, for the preview. */
  receipt?: ReceiptData | null;
  paper?: 58 | 80;
  /** Enabled methods of the business, by sort (sync entity `payment_method`). */
  methods?: PaymentMethod[];
  /** Kasbon (CORE-20): the order's customer, their kasbon and limit, the due dates. Without it kasbon is not offered. */
  kasbon?: KasbonView | null;
  onkasbon?: (method: PaymentMethod, amount: number, due: string, partial: boolean) => void;
  onpickcustomer?: () => void;
  /** Dynamic QRIS (CORE-17): the flow, whether the device has internet, and the paid bill as a payment. Without a flow QRIS is not offered. */
  qris?: QrisFlow | null;
  online?: boolean;
  onqris?: (method: PaymentMethod, captured: QrisCaptured) => void;
  /** Why the last kasbon was not taken, already in words. */
  kasbonError?: string | null;
  /** Digital receipt (CORE-22) on the paid screen. */
  share?: {
    webBase: string;
    businessName: string;
    online: boolean;
    onsave?: (name: string, phone: string) => Promise<string | null>;
  } | null;
}


let {
  pay,
  total,
  onopenshift,
  onpay,
  onremovetender,
  onclose,
  print = null,
  onretryprint,
  onprintnow,
  oncopy,
  receipt = null,
  paper = 58,
  methods = [CASH_METHOD],
  kasbon = null,
  onkasbon,
  onpickcustomer,
  qris = null,
  online = true,
  onqris,
  kasbonError = null,
  share = null,
}: Props = $props();

let digits = $state("");
let openDigits = $state("");
let methodCode = $state("cash");
let reference = $state("");
let qrisBusy = $state(false);

// Each time a step starts, the number fields start empty and cash is chosen.
$effect(() => {
  if (pay.step === "cash" || pay.step === "shift") {
    digits = "";
    openDigits = "";
    reference = "";
    methodCode = (methods.find((x) => x.kind === "cash") ?? methods[0] ?? CASH_METHOD).code;
  }
});

const method = $derived(methods.find((x) => x.code === methodCode) ?? CASH_METHOD);
const isCash = $derived(method.kind === "cash");
const settled = $derived(
  settlePayments(
    total,
    pay.tenders.map((t) => ({ kind: t.kind === "cash" ? "cash" : "other", tendered: t.tendered })),
  ),
);
const remaining = $derived(settled.remaining);
const typed = $derived(digitsToAmount(digits));
// A manual method starts at the rest of the bill; the cashier types a smaller amount for a split.
const manualAmount = $derived(digits === "" ? remaining : typed);
const quick = $derived(quickAmounts(remaining));
const open = $derived(pay.step !== "closed");
const isKasbon = $derived(method.kind === "receivable");
const isQris = $derived(method.kind === "qris" && qris !== null);
// A bill being made or waiting keeps the method: switching would leave a paid bill with no sale to take it.
const methodOptions = $derived(
  methods.map((o) => ({
    value: o.code,
    label: o.kind === "qris" && qris && !online ? `${o.name} · ${m.qris.offline}` : o.name,
    disabled:
      (qrisBusy && o.code !== methodCode) ||
      !(
        payable(o) ||
        (o.kind === "receivable" && kasbon !== null && onkasbon !== undefined) ||
        (o.kind === "qris" && qris !== null && online)
      ),
  })),
);
// QRIS asks for the rest of the bill, or a smaller typed amount for a mixed payment (never more than is due).
const qrisAmount = $derived(digits === "" ? remaining : Math.min(typed, remaining));
const wide = $derived(pay.step === "cash" || pay.step === "done");

function payCash(amount: number): void {
  onpay(method, amount, {});
}

function payManual(partial: boolean): void {
  onpay(method, manualAmount, { partial, reference });
  digits = "";
  reference = "";
}

function partialCash(): void {
  onpay(method, typed, { partial: true });
  digits = "";
}

function errorText(e: NonNullable<PayState["error"]>): string {
  if (e === "shift_failed") return m.pay.errors.failed;
  return m.pay.errors[e];
}
</script>

<Dialog.Root {open} onOpenChange={(o) => !o && onclose()}>
  <Dialog.Content
    showCloseButton={false}
    class={wide ? "max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-[800px]" : "sm:max-w-[420px]"}
    data-testid="pay-dialog"
  >
    {#if pay.step === "shift"}
      <Dialog.Header>
        <Dialog.Title>{m.shift.title}</Dialog.Title>
        <Dialog.Description>{m.shift.description}</Dialog.Description>
      </Dialog.Header>
      <AmountPad
        class="mx-auto"
        label={m.shift.label}
        bind:value={openDigits}
        disabled={pay.busy}
        submit={m.shift.open}
        amountTestId="opening-cash"
        onsubmit={onopenshift}
      />
      {#if pay.error}
        <Alert variant="destructive"><AlertDescription>{m.shift.failed}</AlertDescription></Alert>
      {/if}
      <Dialog.Footer>
        <Button variant="ghost" class="h-[48px]" disabled={pay.busy} onclick={onclose}>{m.pay.back}</Button>
      </Dialog.Footer>
    {:else if pay.step === "cash"}
      <Dialog.Header class="flex-row items-baseline justify-between gap-4">
        <div class="grid gap-1">
          <Dialog.Title>{m.pay.title}</Dialog.Title>
          <Dialog.Description class="sr-only">{fill(m.pay.description, { total: formatIDR(total) })}</Dialog.Description>
        </div>
        <p class="grid justify-items-end">
          <span class="text-[13px] text-foreground-2">{pay.tenders.length > 0 ? m.pay.remaining : m.pay.total}</span>
          <span class="num text-[30px] leading-none font-medium tracking-[-0.8px]" data-testid="pay-total">{formatIDR(pay.tenders.length > 0 ? remaining : total)}</span>
          {#if pay.tenders.length > 0}<span class="num text-[13px] text-foreground-2" data-testid="pay-grand-total">{m.pay.total} {formatIDR(total)}</span>{/if}
        </p>
      </Dialog.Header>

      {#if methods.length > 1}
        <SegmentedControl class="w-full flex-wrap [&>button]:flex-1" options={methodOptions} value={methodCode} label={m.pay.methods} testid="pay-method" onchange={(v) => { methodCode = v; digits = ""; }} />
      {/if}

      {#if pay.tenders.length > 0}
        <section class="grid gap-1.5" aria-label={m.pay.tenders} data-testid="tenders">
          <h3 class="text-[13px] font-medium text-foreground-2">{m.pay.tenders}</h3>
          <ul class="grid rounded-lg border border-border">
            {#each pay.tenders as t, i (t.id)}
              <li class="flex items-center justify-between gap-3 border-b border-border-2 ps-3 text-[14px] last:border-b-0">
                <span class="min-w-0 truncate">{t.method_name}{#if t.reference} · {t.reference}{/if}</span>
                <span class="flex items-center gap-1">
                  <span class="num font-medium">{formatIDR(settled.payments[i]?.amount ?? t.tendered)}</span>
                  {#if t.kind !== "qris"}
                    <button
                      type="button"
                      class="grid size-[48px] place-items-center rounded-md text-foreground-2 hover:bg-accent hover:text-foreground focus-visible:outline-2 focus-visible:outline-ring"
                      aria-label={fill(m.pay.removeTender, { method: t.method_name, amount: formatIDR(t.tendered) })}
                      disabled={pay.busy}
                      onclick={() => onremovetender?.(t.id)}
                    ><XIcon aria-hidden="true" class="size-5" /></button>
                  
                  {/if}
                </span>
              </li>
            {/each}
          </ul>
        </section>
      {/if}

      {#if isKasbon && kasbon}
        <KasbonPanel
          {remaining}
          customer={kasbon.customer}
          outstanding={kasbon.outstanding}
          limit={kasbon.limit}
          defaultDue={kasbon.defaultDue}
          today={kasbon.today}
          maxDue={kasbon.maxDue}
          busy={pay.busy}
          onpickcustomer={() => onpickcustomer?.()}
          onpay={(amount, due, partial) => onkasbon?.(method, amount, due, partial)}
        />
        {#if kasbonError}
          <Alert variant="destructive" data-testid="kasbon-error"><AlertDescription>{kasbonError}</AlertDescription></Alert>
        {/if}
      {:else if isQris && qris}
        <div class="grid gap-5 sm:grid-cols-[1fr_320px]">
          <QrisPanel flow={qris} {method} amount={qrisAmount} {online} oncaptured={(c) => onqris?.(method, c)} onbusy={(b) => (qrisBusy = b)} />
          {#if !qrisBusy}
            <AmountPad label={m.pay.amount} bind:value={digits} disabled={pay.busy} showSubmit={false} amountTestId="qris-pad" />
          {/if}
        </div>
      {:else if isCash}
        <div class="grid gap-5 sm:grid-cols-[1fr_320px]">
          <div class="grid content-start gap-3">
            <Button
              class="h-[56px] justify-between px-4 text-[16px] font-semibold"
              disabled={pay.busy}
              data-testid="quick-exact"
              onclick={() => payCash(remaining)}
            >
              <span>{m.pay.exact}</span><span class="num">{formatIDR(remaining)}</span>
            </Button>
            {#if quick.length > 0}
              <p class="text-[13px] text-foreground-2">{m.pay.quick}</p>
              <div class="grid grid-cols-2 gap-2">
                {#each quick as amount (amount)}
                  <Button
                    variant="outline"
                    class="num h-[56px] text-[16px]"
                    disabled={pay.busy}
                    data-testid="quick-amount"
                    onclick={() => payCash(amount)}
                  >{formatIDR(amount)}</Button>
                {/each}
              </div>
            {/if}
            <div class="mt-1 grid gap-2 rounded-lg border border-border bg-surface-sunken p-4 text-[15px]" aria-live="polite">
              <p class="flex items-baseline justify-between">
                <span class="text-foreground-2">{m.pay.received}</span>
                <span class="num text-[22px] font-medium" data-testid="tendered">{formatIDR(typed)}</span>
              </p>
              {#if digits !== "" && typed >= remaining}
                <p class="flex items-baseline justify-between border-t border-dashed border-input pt-2">
                  <span class="text-foreground-2">{m.pay.change}</span>
                  <span class="num text-[22px] font-semibold text-success-text" data-testid="change-preview">{formatIDR(typed - remaining)}</span>
                </p>
              {:else if digits !== "" && typed > 0}
                <p class="border-t border-dashed border-input pt-2 text-[14px] font-medium text-destructive-text" data-testid="short">{fill(m.pay.short, { amount: formatIDR(remaining - typed) })}</p>
                <Button variant="outline" class="h-[48px]" disabled={pay.busy} data-testid="pay-partial" onclick={partialCash}>{m.pay.partial}</Button>
              {:else}
                <p class="text-[13px] text-muted-foreground">{m.pay.typed}</p>
              {/if}
            </div>
            <Slot name="cashier.payment_panel" props={{ total }} />
          </div>
          <Numpad
            bind:value={digits}
            disabled={pay.busy}
            labels={m.pay.numpad}
            onsubmit={(d) => payCash(digitsToAmount(d))}
          />
        </div>
      {:else}
        <div class="grid gap-5 sm:grid-cols-[1fr_320px]">
          <div class="grid content-start gap-3">
            <div class="grid gap-1 rounded-lg border border-border bg-surface-sunken p-4">
              <span class="text-[13px] text-foreground-2">{fill(m.pay.manualTitle, { method: method.name })}</span>
              <span class="num text-[28px] font-medium" data-testid="manual-amount">{formatIDR(manualAmount)}</span>
              {#if digits !== ""}
                <Button variant="ghost" class="h-[44px] justify-self-start px-2 text-[14px]" onclick={() => (digits = "")}>{m.pay.payFull}</Button>
              {/if}
            </div>
            <label class="grid gap-1.5">
              <span class="text-[13px] font-medium">{m.pay.reference}</span>
              <input
                type="text"
                class="h-[48px] rounded-md border border-input bg-card px-3 text-[15px] focus-visible:border-ring focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-ring"
                placeholder={m.pay.referencePlaceholder}
                maxlength={MAX_REFERENCE}
                data-no-scan
                data-testid="pay-reference"
                bind:value={reference}
              />
            </label>
            {#if manualAmount > remaining}
              <p class="text-[14px] font-medium text-destructive-text" role="alert">{m.pay.errors.over}</p>
            {/if}
            <Button
              class="h-[56px] justify-between px-4 text-[16px] font-semibold"
              disabled={pay.busy || manualAmount <= 0 || manualAmount > remaining}
              data-testid="pay-manual"
              onclick={() => payManual(manualAmount < remaining)}
            >
              <span>{manualAmount < remaining ? m.pay.partial : m.pay.confirm}</span><span class="num">{formatIDR(manualAmount)}</span>
            </Button>
            <Slot name="cashier.payment_panel" props={{ total }} />
          </div>
          <AmountPad label={m.pay.amount} bind:value={digits} disabled={pay.busy} showSubmit={false} amountTestId="manual-pad" />
        </div>
      {/if}
      {#if pay.error}
        <Alert variant="destructive" data-testid="pay-error">
          <AlertDescription>{errorText(pay.error)}</AlertDescription>
        </Alert>
      {/if}
      <Dialog.Footer class="items-center gap-2">
        {#if pay.tenders.length > 0}<p class="me-auto text-[13px] text-foreground-2">{m.pay.backWarn}</p>{/if}
        <Button variant="outline" class="h-[48px]" disabled={pay.busy} onclick={onclose}>{m.pay.back}</Button>
      </Dialog.Footer>
    {:else if pay.step === "done" && pay.sale}
      {@const sale = pay.sale}
      <div class="grid gap-6 sm:grid-cols-[1fr_auto]">
        <div class="grid content-start gap-4">
          <Dialog.Header>
            <div class="flex items-center gap-2 text-success-text">
              <CheckCircleIcon aria-hidden="true" class="size-7" weight="fill" />
              <Dialog.Title class="text-[20px]">{m.paid.title}</Dialog.Title>
            </div>
            <Dialog.Description class="num">{fill(m.paid.number, { number: sale.number })}</Dialog.Description>
          </Dialog.Header>

          <div class="grid gap-1 rounded-lg border border-success-border bg-success-soft px-4 py-3">
            <p class="text-[14px] font-medium text-success-text">{m.paid.change}</p>
            <p class="num text-[44px] leading-tight font-semibold tracking-[-1.5px] text-foreground" data-testid="paid-change">{formatIDR(sale.change)}</p>
            <p class="text-[13px] text-foreground-2">{sale.change > 0 ? m.paid.drawer : m.paid.noChange}</p>
          </div>

          <dl class="grid gap-1.5 text-[15px]">
            <div class="flex justify-between"><dt class="text-foreground-2">{m.paid.total}</dt><dd class="num" data-testid="paid-total">{formatIDR(sale.total)}</dd></div>
            {#if (sale.payments?.length ?? 0) > 1 || sale.payments?.some((p) => p.kind !== "cash")}
              {#each sale.payments ?? [] as p (p.id)}
                <div class="flex justify-between" data-testid="paid-payment"><dt class="text-foreground-2">{p.method_name}{#if p.reference} · {p.reference}{/if}</dt><dd class="num">{formatIDR(p.tendered ?? p.amount)}</dd></div>
              {/each}
            {:else}
              <div class="flex justify-between"><dt class="text-foreground-2">{m.paid.received}</dt><dd class="num" data-testid="paid-tendered">{formatIDR(sale.tendered)}</dd></div>
            {/if}
          </dl>

          <div class="grid gap-2" data-testid="print-status" aria-live="polite">
            {#if print?.receipt === "printing"}
              <p class="text-[14px] text-foreground-2" data-testid="print-printing">{m.print.printing}</p>
            {:else if print?.receipt === "done"}
              <div class="flex items-center justify-between gap-3">
                <p class="text-[14px] text-success-text" data-testid="print-done">{m.print.done}</p>
                <Button variant="outline" class="h-[48px]" data-testid="print-copy" onclick={() => oncopy?.(sale.order_id)}>{m.print.copy}</Button>
              </div>
            {:else if print?.receipt === "failed"}
              <Alert variant="warning" data-testid="print-failed">
                <AlertTitle>{m.print.failedTitle}</AlertTitle>
                <AlertDescription>
                  {m.print.reasons[print.failure ?? "unknown"]} {m.print.saved}
                </AlertDescription>
                <Button
                  variant="outline"
                  class="mt-2 h-[48px]"
                  data-testid="print-retry"
                  onclick={() => (print.receiptJobId ? onretryprint?.(print.receiptJobId) : onprintnow?.(sale.order_id))}
                >{m.print.retry}</Button>
              </Alert>
            {:else if print?.receipt === "off"}
              <div class="flex items-center justify-between gap-3">
                <p class="text-[14px] text-foreground-2" data-testid="print-off">{m.print.off}</p>
                <Button variant="outline" class="h-[48px]" data-testid="print-now" onclick={() => onprintnow?.(sale.order_id)}>{m.print.printNow}</Button>
              </div>
            {/if}
            {#if print?.drawer === "expired"}
              <Alert variant="warning" data-testid="drawer-expired"><AlertDescription>{m.print.drawerExpired}</AlertDescription></Alert>
            {/if}
          </div>

          {#if share && sale.receipt_token}
            <ReceiptShare token={sale.receipt_token} number={sale.number} businessName={share.businessName} webBase={share.webBase} phone={sale.customer?.phone ?? null} online={share.online} onsave={sale.customer ? undefined : share.onsave} />
          {/if}

          <Slot name="cashier.after_payment" props={{ sale }} />

          <Button class="h-[56px] w-full text-[17px] font-semibold" data-testid="new-order" onclick={onclose}>{m.paid.next}</Button>
        </div>
        {#if receipt}
          <div class="hidden max-h-[70dvh] overflow-y-auto rounded-lg bg-secondary p-3 sm:block">
            <ReceiptPreview data={receipt} {paper} labels={{ label: m.paid.receipt }} />
          </div>
        {/if}
      </div>
    {/if}
  </Dialog.Content>
</Dialog.Root>

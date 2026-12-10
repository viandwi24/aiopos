<script lang="ts">
// The receipt on screen, from the same `ReceiptData` the printer gets (CORE-21): paper-white, mono, narrow. Used after
// payment (cashier) and for receipt settings (admin). It is a picture of the paper, so it shows no buttons.
import { qrMatrix, qrPath } from "../../../print/qr.js";
import type { ReceiptData } from "../../../print/receipt.js";
import { cn } from "../utils.js";
import { formatIDR } from "./format.js";
import { type ReceiptLabels, uiMessages } from "./messages.js";

type Props = {
  data: ReceiptData;
  labels?: Partial<ReceiptLabels>;
  /** 58 or 80 mm paper: only changes the width on screen. */
  paper?: 58 | 80;
  /** A reprint: marked "SALINAN" like the paper (CORE-34 rule 3). */
  copy?: boolean;
  class?: string;
};

let { data, labels, paper = 58, copy = false, class: className }: Props = $props();

const t = $derived({ ...uiMessages.receipt, ...labels });
const qty = (n: number) => String(n).replace(".", ",");
// The digital receipt link as a QR, like the paper (CORE-22); a link too long for a QR shows as text.
const qr = $derived(data.qrUrl ? qrMatrix(data.qrUrl) : null);
</script>

<figure
  data-slot="receipt-preview"
  aria-label={t.label}
  class={cn(
    "grid gap-2 rounded-md border border-border bg-card px-4 py-4 font-mono text-[12px] leading-snug text-foreground",
    paper === 80 ? "w-[340px]" : "w-[264px]",
    className,
  )}
>
  <header class="grid justify-items-center gap-0.5 text-center">
    <p class="text-[13px] font-semibold">{data.businessName}</p>
    {#if data.outletName}<p>{data.outletName}</p>{/if}
    {#if data.address}<p class="text-foreground-2">{data.address}</p>{/if}
    {#if copy}<p class="mt-1 text-[13px] font-semibold" data-testid="receipt-copy">*** {t.copy} ***</p>{/if}
    {#if data.banner}<p class="mt-1 text-[13px] font-semibold" data-testid="receipt-banner">*** {data.banner} ***</p>{/if}
  </header>
  <div class="grid gap-0.5 border-t border-dashed border-input pt-2 text-foreground-2">
    <p class="flex justify-between gap-2"><span>{data.receiptNo}</span><span>{data.issuedAt}</span></p>
    {#if data.sequence}<p>{t.sequence}: {data.sequence}</p>{/if}
    {#if data.cashier}<p>{t.cashier}: {data.cashier}</p>{/if}
    {#if data.customer}<p>{t.customer}: {data.customer}</p>{/if}
    {#if data.customer && data.customerAddress}<p class="ps-2">{data.customerAddress}</p>{/if}
    {#if data.refersTo}<p>{t.refersTo}: {data.refersTo}</p>{/if}
  </div>
  <ul class="grid gap-1.5 border-t border-dashed border-input pt-2">
    {#each data.lines as line, i (i)}
      <li>
        <p class="break-words">{line.name}</p>
        {#each line.options ?? [] as option, j (j)}<p class="ps-2 text-foreground-2">- {option}</p>{/each}
        <p class="flex justify-between gap-2"><span class="text-foreground-2">{qty(line.qty)} x {formatIDR(line.unitPrice)}</span><span>{formatIDR(line.total)}</span></p>
      </li>
    {/each}
  </ul>
  <dl class="grid gap-0.5 border-t border-dashed border-input pt-2">
    {#if data.totalQty !== undefined}<div class="flex justify-between"><dt>{t.totalQty}</dt><dd>{qty(data.totalQty)}</dd></div>{/if}
    <div class="flex justify-between"><dt>{t.subtotal}</dt><dd>{formatIDR(data.subtotal)}</dd></div>
    {#if data.discount}<div class="flex justify-between"><dt>{t.discount}</dt><dd>−{formatIDR(data.discount)}</dd></div>{/if}
    {#if data.serviceFee}<div class="flex justify-between"><dt>{t.service}</dt><dd>{formatIDR(data.serviceFee)}</dd></div>{/if}
    {#each data.fees ?? [] as f, i (i)}{#if f.amount}<div class="flex justify-between"><dt>{f.label}</dt><dd>{formatIDR(f.amount)}</dd></div>{/if}{/each}
    {#each data.taxes ?? [] as x, i (i)}{#if x.amount}<div class="flex justify-between"><dt>{x.label}</dt><dd>{formatIDR(x.amount)}</dd></div>{/if}{/each}
    {#if data.tax && !(data.taxes && data.taxes.length > 0)}<div class="flex justify-between"><dt>{data.taxPercent ? `${t.tax} (${data.taxPercent}%)` : t.tax}</dt><dd>{formatIDR(data.tax)}</dd></div>{/if}
    {#if data.rounding}<div class="flex justify-between"><dt>{t.rounding}</dt><dd>{formatIDR(data.rounding)}</dd></div>{/if}
    <div class="flex justify-between text-[13px] font-semibold"><dt>{t.total}</dt><dd>{formatIDR(data.total)}</dd></div>
    {#each data.payments as p, i (i)}
      <div class="flex justify-between"><dt>{p.method}</dt><dd>{formatIDR(p.amount)}</dd></div>
    {/each}
    {#if data.change}<div class="flex justify-between"><dt>{t.change}</dt><dd>{formatIDR(data.change)}</dd></div>{/if}
    {#each data.notes ?? [] as n, i (i)}
      <div class="flex justify-between gap-2"><dt>{n.label}</dt><dd>{n.value}</dd></div>
    {/each}
  </dl>
  {#if data.signature}
    <div class="grid gap-6 pt-1" data-testid="receipt-signature"><p>{t.signature}</p><p class="w-1/2 border-b border-foreground"></p></div>
  {/if}
  {#if data.footer}<p class="border-t border-dashed border-input pt-2 text-center text-foreground-2">{data.footer}</p>{/if}
  {#if data.qrUrl}
    {#if qr}
      <svg
        class="mx-auto size-[132px] bg-white text-black"
        viewBox={`0 0 ${qr.length + 8} ${qr.length + 8}`}
        role="img"
        aria-label={t.qr}
        data-testid="receipt-qr"
        shape-rendering="crispEdges"
      ><path d={qrPath(qr)} fill="currentColor" /></svg>
    {:else}
      <p class="break-all text-center text-foreground-2" data-testid="receipt-qr-text">{data.qrUrl}</p>
    {/if}
  {/if}
</figure>

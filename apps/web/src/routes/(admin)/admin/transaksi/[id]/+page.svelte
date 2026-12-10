<script lang="ts">
// One transaction (CORE-34 rule 2): lines with options and line discounts, order discounts, payments, refunds,
// and who acted and approved. Every figure is the server's. The "Batal & refund" panel is where the void and
// refund actions (another feature) plug in.
import { formatIDR } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import ArrowLeftIcon from "phosphor-svelte/lib/ArrowLeft";
import WarningIcon from "phosphor-svelte/lib/Warning";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { fill } from "#lib/catalog/text.js";
import { OrdersApi } from "#lib/orders/api.js";
import {
  channelText,
  discountLabel,
  lineTitle,
  modifiersOf,
  type OrderDetail,
  orderTypeText,
  qtyText,
  refundReason,
  totalRows,
  voidReason,
} from "#lib/orders/detail.js";
import { orderProblemText, statusTone } from "#lib/orders/filters.js";
import { methodName, type PaymentMethodName } from "#lib/payment-methods/rules.js";
import { businessStore } from "#lib/shell/instance.js";
import { dateTimeIn } from "#lib/time.js";
import PageHeader from "#lib/ui/page-header.svelte";
import Panel from "#lib/ui/panel.svelte";
import { page } from "$app/state";

const m = messages.orders;
const d = m.detail;
const api = new OrdersApi(makeApiClient(), () => session.businessId);

let order = $state<OrderDetail | null>(null);
let error = $state<string | null>(null);
let methods = $state<PaymentMethodName[]>([]);

const tz = $derived(businessStore.timezone);
const id = $derived(page.params.id ?? "");

async function load(target: string) {
  error = null;
  const result = await api.get(target);
  if (target !== id) return;
  if (!result.ok) {
    error = orderProblemText(result.problem);
    return;
  }
  order = result.data;
}

$effect(() => {
  order = null;
  void load(id);
});

// Names of payment methods (`GET /payment-methods/names`, readable by whoever reads this transaction).
$effect(() => {
  void api.paymentMethods().then((r) => {
    if (r.ok) methods = r.data.items;
  });
});

const lineDiscounts = $derived(
  order
    ? new Map(order.discounts.filter((x) => x.order_line_id).map((x) => [x.order_line_id, x]))
    : new Map(),
);
</script>

<svelte:head>
  <title>{order ? fill(d.title, { number: order.number }) : d.back}</title>
</svelte:head>

<main class="grid gap-[14px]">
  <a href="/admin/transaksi" class="inline-flex items-center gap-1.5 justify-self-start text-[13px] text-brand-text hover:underline">
    <ArrowLeftIcon class="size-3.5" aria-hidden="true" />{d.back}
  </a>

  {#if error}
    <Alert variant="destructive" role="alert">
      <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
        {error}
        <Button size="sm" variant="outline" onclick={() => load(id)}>{messages.common.retry}</Button>
      </AlertDescription>
    </Alert>
  {:else if !order}
    <div class="grid gap-3" role="status" aria-label={d.loading}>
      <Skeleton class="h-9 w-64" />
      <Skeleton class="h-48 w-full rounded-xl" />
    </div>
  {:else}
    <PageHeader title={fill(d.title, { number: order.number })} lead={`${dateTimeIn(order.created_at, tz)} · ${order.outlet_name} · ${order.device_code}`}>
      {#snippet actions()}
        {#if order}<Badge variant={statusTone(order.status)}>{m.status[order.status]}</Badge>{/if}
      {/snippet}
    </PageHeader>

    {#if order.total_mismatch}
      <div class="flex items-start gap-2.5 rounded-lg border border-brand-soft-border bg-brand-soft px-3.5 py-2.5 text-[14px] text-brand-soft-text" role="status">
        <WarningIcon class="mt-0.5 size-4 shrink-0" aria-hidden="true" />
        <p>{m.table.mismatchHint}</p>
      </div>
    {/if}

    <div class="grid gap-[14px] lg:grid-cols-[2fr_1fr]">
      <div class="grid content-start gap-[14px]">
        <Panel title={d.lines.title}>
          <div class="overflow-x-auto rounded-lg border border-border">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{d.lines.item}</TableHead>
                  <TableHead class="text-end">{d.lines.qty}</TableHead>
                  <TableHead class="text-end">{d.lines.price}</TableHead>
                  <TableHead class="text-end">{d.lines.total}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {#each order.lines as line (line.id)}
                  {@const mods = modifiersOf(line)}
                  {@const disc = lineDiscounts.get(line.id)}
                  <TableRow data-testid="order-line" class={line.status === "voided" ? "text-muted-foreground" : ""}>
                    <TableCell class="whitespace-normal">
                      <div class="grid gap-0.5">
                        <span class="font-medium {line.status === 'voided' ? 'line-through' : ''}">{lineTitle(line)}</span>
                        {#each mods as mod, i (i)}
                          <span class="text-xs text-muted-foreground">+ {mod.group ? `${mod.group}: ` : ""}{mod.name}{#if mod.price > 0} <span class="num">({formatIDR(mod.price)})</span>{/if}</span>
                        {/each}
                        {#if (line.line_discount ?? 0) > 0}
                          <span class="text-xs text-success-text">{d.lines.discount} <span class="num">−{formatIDR(line.line_discount ?? 0)}</span>{#if disc?.approved_by} · {fill(d.discounts.approved, { name: disc.approved_by.name })}{/if}</span>
                        {/if}
                        {#if line.note}<span class="text-xs text-muted-foreground">{fill(d.lines.note, { note: line.note })}</span>{/if}
                        {#if line.status === "voided"}
                          <span class="text-xs text-destructive-text">
                            {line.voided_by ? fill(d.lines.voidedBy, { by: line.voided_by.name }) : d.lines.voided}{#if line.void_approved_by}, {fill(d.lines.approvedBy, { by: line.void_approved_by.name })}{/if}{#if line.void_reason} · {voidReason(line.void_reason)}{/if}{#if line.void_reason_note} ({line.void_reason_note}){/if}
                          </span>
                        {/if}
                      </div>
                    </TableCell>
                    <TableCell numeric>{qtyText(line.qty)}</TableCell>
                    <TableCell numeric>{formatIDR(line.unit_price + (line.modifiers_total ?? 0))}</TableCell>
                    <TableCell numeric>{formatIDR(line.net)}</TableCell>
                  </TableRow>
                {/each}
              </TableBody>
            </Table>
          </div>
          <dl class="grid gap-1.5 text-[14px] sm:ms-auto sm:w-80" data-testid="order-totals">
            {#each totalRows(order) as row (row.id)}
              <div class="flex justify-between gap-4 {row.strong ? 'border-t border-dashed border-input pt-1.5 font-semibold' : ''}">
                <dt class={row.strong ? "" : "text-foreground-2"}>{row.label}</dt>
                <dd class="num">{row.minus ? "−" : ""}{formatIDR(row.amount)}</dd>
              </div>
            {/each}
          </dl>
        </Panel>

        <Panel title={d.discounts.title}>
          {#if order.discounts.length === 0}
            <p class="text-[14px] text-muted-foreground">{d.discounts.none}</p>
          {:else}
            <ul class="grid divide-y divide-border-2">
              {#each order.discounts as discount (discount.id)}
                {@const label = discountLabel(discount, order.lines)}
                <li class="flex flex-wrap items-start justify-between gap-3 py-2 text-[14px]" data-testid="order-discount">
                  <div class="grid gap-0.5">
                    <span class="font-medium">{label.title} <span class="num text-foreground-2">{label.rule}</span></span>
                    <span class="text-xs text-muted-foreground">
                      {fill(d.discounts.by, { name: discount.created_by.name })}{#if discount.approved_by} · {fill(d.discounts.approved, { name: discount.approved_by.name })}{/if}{#if discount.reason} · {fill(d.discounts.reason, { reason: discount.reason })}{/if}
                    </span>
                  </div>
                  <span class="num">−{formatIDR(discount.amount)}</span>
                </li>
              {/each}
            </ul>
          {/if}
        </Panel>

        <Panel title={d.payments.title}>
          {#if order.payments.length === 0}
            <p class="text-[14px] text-muted-foreground">{d.payments.none}</p>
          {:else}
            <ul class="grid divide-y divide-border-2">
              {#each order.payments as payment (payment.id)}
                <li class="flex flex-wrap items-start justify-between gap-3 py-2 text-[14px] {payment.status === 'voided' ? 'text-muted-foreground' : ''}" data-testid="order-payment">
                  <div class="grid gap-0.5">
                    <span class="font-medium">{methodName(payment.method_code, methods)}{#if payment.status === "voided"} <Badge variant="destructive">{d.payments.voided}</Badge>{/if}</span>
                    <span class="text-xs text-muted-foreground">
                      {dateTimeIn(payment.created_at, tz)}{#if payment.created_by} · {fill(d.payments.by, { name: payment.created_by.name })}{/if}{#if payment.tendered != null && payment.change_due != null} · <span class="num">{fill(d.payments.tendered, { amount: formatIDR(payment.tendered), change: formatIDR(payment.change_due) })}</span>{/if}{#if payment.reference} · {fill(d.payments.reference, { ref: payment.reference })}{/if}
                    </span>
                  </div>
                  <span class="num {payment.status === 'voided' ? 'line-through' : ''}">{formatIDR(payment.amount)}</span>
                </li>
              {/each}
            </ul>
          {/if}
        </Panel>

        <Panel title={d.refunds.title}>
          {#if order.refunds.length === 0}
            <p class="text-[14px] text-muted-foreground">{d.refunds.none}</p>
          {:else}
            <ul class="grid divide-y divide-border-2">
              {#each order.refunds as refund (refund.id)}
                <li class="grid gap-1 py-2 text-[14px]" data-testid="order-refund">
                  <div class="flex flex-wrap justify-between gap-3">
                    <span class="font-medium">{refundReason(refund.reason_code)}{#if refund.reason_note} · <span class="font-normal">{refund.reason_note}</span>{/if}</span>
                    <span class="num">−{formatIDR(refund.total)}</span>
                  </div>
                  <span class="text-xs text-muted-foreground">
                    {dateTimeIn(refund.created_at, tz)} · {fill(d.refunds.by, { name: refund.created_by.name, approver: refund.approved_by.name })} · {refund.restock ? d.refunds.restock : d.refunds.noRestock}
                  </span>
                  {#each refund.payments as back, i (i)}
                    <span class="text-xs text-foreground-2">
                      {methodName(back.method_code ?? "", methods)}{#if back.manual} ({d.refunds.manual}){/if}: <span class="num">{formatIDR(back.amount ?? 0)}</span>
                    </span>
                  {/each}
                </li>
              {/each}
            </ul>
          {/if}
        </Panel>
      </div>

      <div class="grid content-start gap-[14px]">
        <Panel>
          <dl class="grid gap-2.5 text-[14px]">
            {#each [
              [d.meta.outlet, order.outlet_name],
              [d.meta.device, `${order.device_code} · ${order.device_name}`],
              [d.meta.channel, channelText(order.channel)],
              [d.meta.orderType, orderTypeText(order.order_type)],
              [d.meta.label, order.label ?? ""],
              [d.meta.customer, order.customer_name ?? ""],
              [d.meta.createdBy, order.created_by.name],
              [d.meta.createdAt, dateTimeIn(order.created_at, tz)],
              [d.meta.closedBy, order.closed_by?.name ?? ""],
              [d.meta.closedAt, dateTimeIn(order.closed_at, tz)],
            ] as const as [label, value] (label)}
              {#if value}
                <div class="grid gap-0.5"><dt class="text-[13px] text-muted-foreground">{label}</dt><dd>{value}</dd></div>
              {/if}
            {/each}
            {#if order.shift_id}
              <div class="grid gap-0.5">
                <dt class="text-[13px] text-muted-foreground">{d.meta.shift}</dt>
                <dd><a class="text-brand-text hover:underline" href={`/admin/shift/${order.shift_id}`}>{d.meta.openShift}</a></dd>
              </div>
            {/if}
          </dl>
        </Panel>

        {#if order.status === "voided"}
          <Panel title={d.void.title}>
            <dl class="grid gap-1 text-[14px]">
              {#if order.voided_by}<dd>{fill(d.void.by, { name: order.voided_by.name })} · {dateTimeIn(order.voided_at, tz)}</dd>{/if}
              {#if order.void_approved_by}<dd>{fill(d.void.approved, { name: order.void_approved_by.name })}</dd>{/if}
              {#if order.void_reason}<dd class="text-foreground-2">{fill(d.void.reason, { reason: voidReason(order.void_reason) })}{#if order.void_reason_note} · {order.void_reason_note}{/if}</dd>{/if}
            </dl>
          </Panel>
        {/if}

        <!--
          VOID / REFUND ACTIONS SLOT. The "Batal & refund" actions (CORE-23, CORE-24) are built by another feature:
          put its buttons here, reload this order after they succeed. Nothing is wired yet on purpose.
        -->
        <Panel title={d.actions.title} testid="order-actions-slot">
          <p class="text-[13px] text-muted-foreground">{d.actions.soon}</p>
        </Panel>
      </div>
    </div>
  {/if}
</main>

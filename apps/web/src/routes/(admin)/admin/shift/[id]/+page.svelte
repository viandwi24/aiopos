<script lang="ts">
// One shift (CORE-25, CORE-27): expected cash part by part, counted cash and the variance (highlighted with a
// word, never colour alone), sales per payment method, and every cash movement with who did and approved it.
// Without `shift.view_expected` the server sends null and the expected figures are not drawn.
import { formatIDR } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import ArrowLeftIcon from "phosphor-svelte/lib/ArrowLeft";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { fill } from "#lib/catalog/text.js";
import { methodName, type PaymentMethodName } from "#lib/payment-methods/rules.js";
import { businessStore } from "#lib/shell/instance.js";
import { ShiftsApi } from "#lib/shifts/api.js";
import {
  breakdownRows,
  type ShiftDetail,
  shiftProblemText,
  statusVariant,
  varianceView,
} from "#lib/shifts/summary.js";
import { clockIn, dateTimeIn } from "#lib/time.js";
import PageHeader from "#lib/ui/page-header.svelte";
import Panel from "#lib/ui/panel.svelte";
import { page } from "$app/state";

const m = messages.shifts;
const d = m.detail;
const api = new ShiftsApi(makeApiClient(), () => session.businessId);

let shift = $state<ShiftDetail | null>(null);
let error = $state<string | null>(null);
let methods = $state<PaymentMethodName[]>([]);

const tz = $derived(businessStore.timezone);
const id = $derived(page.params.id ?? "");
const rows = $derived(shift ? breakdownRows(shift) : null);
const variance = $derived(varianceView(shift?.variance));

async function load(target: string) {
  error = null;
  const result = await api.get(target);
  if (target !== id) return;
  if (!result.ok) {
    error = shiftProblemText(result.problem);
    return;
  }
  shift = result.data;
}

$effect(() => {
  shift = null;
  void load(id);
});

$effect(() => {
  void api.paymentMethods().then((r) => {
    if (r.ok) methods = r.data.items;
  });
});

const toneBox = {
  success: "border-success-border bg-success-soft text-success-text",
  warning: "border-warning bg-warning-soft text-warning-text",
  destructive: "border-destructive bg-destructive-soft text-destructive-text",
  hidden: "",
};
</script>

<svelte:head>
  <title>{shift ? fill(d.title, { device: shift.device_code }) : d.back}</title>
</svelte:head>

<main class="grid gap-[14px]">
  <a href="/admin/shift" class="inline-flex items-center gap-1.5 justify-self-start text-[13px] text-brand-text hover:underline">
    <ArrowLeftIcon class="size-3.5" aria-hidden="true" />{d.back}
  </a>

  {#if error}
    <Alert variant="destructive" role="alert">
      <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
        {error}
        <Button size="sm" variant="outline" onclick={() => load(id)}>{messages.common.retry}</Button>
      </AlertDescription>
    </Alert>
  {:else if !shift}
    <div class="grid gap-3" role="status" aria-label={d.loading}>
      <Skeleton class="h-9 w-64" />
      <Skeleton class="h-48 w-full rounded-xl" />
    </div>
  {:else}
    <PageHeader
      title={fill(d.title, { device: `${shift.device_code} · ${shift.device_name}` })}
      lead={`${shift.outlet_name} · ${dateTimeIn(shift.opened_at, tz)}${shift.closed_at ? ` – ${clockIn(shift.closed_at, tz)}` : ""}`}
    >
      {#snippet actions()}
        {#if shift}
        <Badge variant={statusVariant(shift.status)}>{m.status[shift.status]}</Badge>
        <Button variant="outline" size="sm" href={`/admin/transaksi?shift=${shift.id}`}>{d.sales.openOrders}</Button>
        {/if}
      {/snippet}
    </PageHeader>

    {#if shift.review_code}
      <p class="rounded-lg border border-brand-soft-border bg-brand-soft px-3.5 py-2.5 text-[14px] text-brand-soft-text" role="status">{fill(d.meta.review, { code: shift.review_code })}</p>
    {/if}

    <div class="grid gap-[14px] lg:grid-cols-[3fr_2fr]">
      <div class="grid content-start gap-[14px]">
        <Panel title={d.cash.title} description={shift.status === "open" && shift.expected_cash != null ? d.cash.openNote : undefined} testid="shift-cash">
          <dl class="grid gap-1.5 text-[14px]">
            {#if rows}
              {#each rows as row (row.id)}
                <div class="flex justify-between gap-4">
                  <dt class="text-foreground-2">{row.sign ? `${row.sign} ` : ""}{row.label}</dt>
                  <dd class="num">{formatIDR(row.amount)}</dd>
                </div>
              {/each}
            {:else}
              <div class="flex justify-between gap-4">
                <dt class="text-foreground-2">{d.cash.opening}</dt>
                <dd class="num">{formatIDR(shift.opening_cash)}</dd>
              </div>
            {/if}
            {#if shift.expected_cash != null}
              <div class="flex justify-between gap-4 border-t border-dashed border-input pt-1.5 font-semibold" data-testid="expected-cash">
                <dt>{d.cash.expected}</dt>
                <dd class="num">{formatIDR(shift.expected_cash)}</dd>
              </div>
            {/if}
            <div class="flex justify-between gap-4 {shift.expected_cash == null ? 'border-t border-dashed border-input pt-1.5' : ''} font-semibold">
              <dt>{d.cash.counted}</dt>
              <dd class="num">{shift.counted_cash != null ? formatIDR(shift.counted_cash) : d.cash.notCounted}</dd>
            </div>
          </dl>
          {#if variance.tone !== "hidden"}
            <div class="flex items-center justify-between gap-3 rounded-lg border px-3.5 py-2.5 {toneBox[variance.tone]}" data-testid="shift-variance">
              <span class="text-[14px] font-semibold">{d.cash.variance}: {variance.label}</span>
              <span class="num text-[22px] font-medium tracking-[-0.5px]">{variance.amount}</span>
            </div>
          {:else if shift.status !== "open" && shift.expected_cash == null}
            <p class="text-[13px] text-muted-foreground">{m.variance.hidden}</p>
          {/if}
          {#if shift.close_note || shift.note_required}
            <div class="grid gap-0.5 text-[14px]">
              <p class="text-[13px] text-muted-foreground">{d.meta.note}</p>
              <p>{shift.close_note ?? d.meta.noteRequired}</p>
            </div>
          {/if}
        </Panel>

        <Panel title={d.movements.title}>
          {#if shift.movements.length === 0}
            <p class="text-[14px] text-muted-foreground">{d.movements.none}</p>
          {:else}
            <div class="overflow-x-auto rounded-lg border border-border">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{d.movements.time}</TableHead>
                    <TableHead>{d.movements.kind}</TableHead>
                    <TableHead class="text-end">{d.movements.amount}</TableHead>
                    <TableHead>{d.movements.note}</TableHead>
                    <TableHead>{d.movements.by}</TableHead>
                    <TableHead>{d.movements.approved}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {#each shift.movements as move (move.id)}
                    <TableRow data-testid="cash-movement">
                      <TableCell class="num text-[13px]">{clockIn(move.created_at, tz)}</TableCell>
                      <TableCell>{d.movements.kinds[move.kind]}</TableCell>
                      <TableCell numeric>{move.kind === "pay_out" ? "−" : move.kind === "pay_in" ? "+" : ""}{formatIDR(move.amount)}</TableCell>
                      <TableCell class="whitespace-normal text-[13px] text-foreground-2">{[move.category, move.note].filter(Boolean).join(" · ") || "–"}</TableCell>
                      <TableCell class="text-[13px]">{move.created_by.name}</TableCell>
                      <TableCell class="text-[13px]">{move.approved_by?.name ?? "–"}</TableCell>
                    </TableRow>
                  {/each}
                </TableBody>
              </Table>
            </div>
          {/if}
        </Panel>
      </div>

      <div class="grid content-start gap-[14px]">
        <Panel title={d.sales.title}>
          <dl class="grid grid-cols-[1fr_1.5fr_1fr] overflow-hidden rounded-lg border border-border">
            <div class="grid grid-rows-[1fr_auto] gap-0.5 px-3 py-2.5"><dt class="text-[13px] text-muted-foreground">{d.sales.orders}</dt><dd class="num text-[18px] font-medium">{shift.order_count}</dd></div>
            <div class="grid grid-rows-[1fr_auto] gap-0.5 border-s border-border-2 px-3 py-2.5"><dt class="text-[13px] text-muted-foreground">{d.sales.total}</dt><dd class="num text-[18px] font-medium">{formatIDR(shift.sales_total)}</dd></div>
            <div class="grid grid-rows-[1fr_auto] gap-0.5 border-s border-border-2 px-3 py-2.5"><dt class="text-[13px] text-muted-foreground">{d.sales.voids}</dt><dd class="num text-[18px] font-medium">{shift.void_count}</dd></div>
          </dl>
          <h3 class="text-[13px] font-medium">{d.sales.byMethod}</h3>
          {#if shift.payments.length === 0}
            <p class="text-[14px] text-muted-foreground">{d.sales.none}</p>
          {:else}
            <ul class="grid divide-y divide-border-2 text-[14px]">
              {#each shift.payments as pay (pay.method_code)}
                <li class="flex justify-between gap-3 py-1.5">
                  <span>{methodName(pay.method_code, methods)} <span class="num text-xs text-muted-foreground">×{pay.count}</span></span>
                  <span class="num">{formatIDR(pay.amount)}</span>
                </li>
              {/each}
            </ul>
          {/if}
          {#if (shift.receivable_repayments ?? []).length > 0}
            <h3 class="text-[13px] font-medium">{d.sales.repayments}</h3>
            <p class="text-[13px] text-muted-foreground">{d.sales.repaymentsLead}</p>
            <ul class="grid divide-y divide-border-2 text-[14px]" data-testid="shift-repayments">
              {#each shift.receivable_repayments as pay (pay.method_code)}
                <li class="flex justify-between gap-3 py-1.5">
                  <span>{methodName(pay.method_code, methods)} <span class="num text-xs text-muted-foreground">×{pay.count}</span></span>
                  <span class="num">{formatIDR(pay.amount)}</span>
                </li>
              {/each}
            </ul>
          {/if}
        </Panel>

        <Panel>
          <dl class="grid gap-2.5 text-[14px]">
            <div class="grid gap-0.5"><dt class="text-[13px] text-muted-foreground">{d.meta.openedBy}</dt><dd>{shift.opened_by.name} · <span class="num">{dateTimeIn(shift.opened_at, tz)}</span></dd></div>
            <div class="grid gap-0.5">
              <dt class="text-[13px] text-muted-foreground">{d.meta.closedBy}</dt>
              <dd>{#if shift.closed_by}{shift.closed_by.name} · <span class="num">{dateTimeIn(shift.closed_at, tz)}</span>{:else}{d.meta.stillOpen}{/if}</dd>
            </div>
          </dl>
        </Panel>
      </div>
    </div>
  {/if}
</main>

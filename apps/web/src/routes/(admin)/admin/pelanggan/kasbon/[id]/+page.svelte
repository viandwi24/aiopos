<script lang="ts">
// One kasbon (CORE-20): amount, paid, outstanding and due date from the server, its repayments, and the two
// actions on an open kasbon: record a repayment (customer.manage) and write it off (owner only, with a reason).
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
import { CustomersApi, type Receivable } from "#lib/customers/api.js";
import RepayDialog from "#lib/customers/repay-dialog.svelte";
import {
  canManage,
  canWriteOff,
  customerProblemText,
  dayText,
  dueNote,
  receivableTone,
  repayMethods,
} from "#lib/customers/rules.js";
import WriteOffDialog from "#lib/customers/write-off-dialog.svelte";
import { dayIn } from "#lib/home/summary.js";
import { methodName, type PaymentMethodName } from "#lib/payment-methods/rules.js";
import { businessStore } from "#lib/shell/instance.js";
import { dateTimeIn } from "#lib/time.js";
import PageHeader from "#lib/ui/page-header.svelte";
import Panel from "#lib/ui/panel.svelte";
import { page } from "$app/state";

const m = messages.customers;
const d = m.receivable;
const r = m.receivables;
const api = new CustomersApi(makeApiClient(), () => session.businessId);

let receivable = $state<Receivable | null>(null);
let error = $state<string | null>(null);
let methods = $state<PaymentMethodName[]>([]);
let repayOpen = $state(false);
let writeOffOpen = $state(false);

const id = $derived(page.params.id ?? "");
const tz = $derived(businessStore.timezone);
const today = $derived(dayIn(tz));
const member = $derived(session.business);
// Without settings.manage the method list cannot be read: cash is still always possible.
const choices = $derived.by(() => {
  const found = repayMethods(methods);
  return found.length > 0 ? found : [{ code: "cash", name: methodName("cash", []) }];
});
const outletName = $derived(
  receivable ? (businessStore.outlets.find((o) => o.id === receivable?.outlet_id)?.name ?? null) : null,
);

async function load(target: string) {
  error = null;
  const result = await api.receivable(target);
  if (target !== id) return;
  if (!result.ok) {
    error = result.problem.status === 404 ? d.notFound : customerProblemText(result.problem);
    return;
  }
  receivable = result.data;
}

$effect(() => {
  receivable = null;
  void load(id);
});

$effect(() => {
  void session.businessId;
  void api.paymentMethods().then((res) => {
    if (res.ok) methods = res.data.items;
  });
});

/** The write answers the kasbon; read it again so the repayments list is the server's. */
function saved(next: Receivable) {
  receivable = { ...next, payments: next.payments ?? receivable?.payments ?? [] };
  void load(next.id);
}
</script>

<svelte:head>
  <title>{receivable ? fill(d.title, { number: receivable.order_number }) : r.title}</title>
</svelte:head>

<main class="grid gap-[14px]">
  <a href="/admin/pelanggan/kasbon" class="inline-flex items-center gap-1.5 justify-self-start text-[13px] text-brand-text hover:underline">
    <ArrowLeftIcon class="size-3.5" aria-hidden="true" />{d.back}
  </a>

  {#if error}
    <Alert variant="destructive" role="alert">
      <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
        {error}
        <Button size="sm" variant="outline" onclick={() => load(id)}>{messages.common.retry}</Button>
      </AlertDescription>
    </Alert>
  {:else if !receivable}
    <div class="grid gap-3" role="status" aria-label={r.loading}>
      <Skeleton class="h-9 w-64" />
      <Skeleton class="h-48 w-full rounded-xl" />
    </div>
  {:else}
    {@const note = dueNote(receivable, today)}
    <PageHeader title={fill(d.title, { number: receivable.order_number })} lead={receivable.customer_name}>
      {#snippet actions()}
        {#if receivable}
          <Badge variant={receivableTone(receivable)}>{r.status[receivable.status]}</Badge>
          {#if receivable.status === "open"}
            {#if canWriteOff(member)}
              <Button variant="outline" onclick={() => (writeOffOpen = true)} data-testid="receivable-write-off">{d.writeOff}</Button>
            {/if}
            {#if canManage(member)}
              <Button onclick={() => (repayOpen = true)} data-testid="receivable-repay">{d.repay}</Button>
            {/if}
          {/if}
        {/if}
      {/snippet}
    </PageHeader>

    {#if receivable.over_limit}
      <Alert><AlertDescription>{d.overLimitNote}</AlertDescription></Alert>
    {/if}

    <div class="grid gap-[14px] lg:grid-cols-[1fr_2fr]">
      <Panel testid="receivable-summary">
        <dl class="grid grid-cols-2 gap-3 text-[14px]">
          <div class="col-span-2 grid gap-0.5">
            <dt class="text-xs text-muted-foreground">{d.outstanding}</dt>
            <dd class="num text-[22px] font-medium" data-testid="receivable-outstanding">{formatIDR(receivable.outstanding)}</dd>
          </div>
          <div class="grid gap-0.5">
            <dt class="text-xs text-muted-foreground">{d.amount}</dt>
            <dd class="num">{formatIDR(receivable.amount)}</dd>
          </div>
          <div class="grid gap-0.5">
            <dt class="text-xs text-muted-foreground">{d.paid}</dt>
            <dd class="num">{formatIDR(receivable.paid)}</dd>
          </div>
          <div class="grid gap-0.5">
            <dt class="text-xs text-muted-foreground">{d.due}</dt>
            <dd class="grid">
              <span class="num">{dayText(receivable.due_date)}</span>
              {#if note}<span class="text-xs {receivable.days_overdue > 0 ? 'text-destructive-text' : 'text-muted-foreground'}">{note}</span>{/if}
            </dd>
          </div>
          <div class="grid gap-0.5">
            <dt class="text-xs text-muted-foreground">{d.created}</dt>
            <dd class="num">{dateTimeIn(receivable.created_at, tz)}</dd>
          </div>
          <div class="grid gap-0.5">
            <dt class="text-xs text-muted-foreground">{d.customer}</dt>
            <dd><a href={`/admin/pelanggan/${receivable.customer_id}`} class="text-brand-text hover:underline">{receivable.customer_name}</a></dd>
          </div>
          <div class="grid gap-0.5">
            <dt class="text-xs text-muted-foreground">{d.order}</dt>
            <dd><a href={`/admin/transaksi/${receivable.order_id}`} class="font-mono text-brand-text hover:underline">{receivable.order_number}</a>{#if outletName}<span class="text-xs text-muted-foreground"> · {outletName}</span>{/if}</dd>
          </div>
          {#if receivable.status === "written_off"}
            <div class="grid gap-0.5">
              <dt class="text-xs text-muted-foreground">{d.writtenOff}</dt>
              <dd class="num">{formatIDR(receivable.written_off_amount ?? 0)} · {dateTimeIn(receivable.written_off_at, tz)}</dd>
            </div>
            <div class="col-span-2 grid gap-0.5">
              <dt class="text-xs text-muted-foreground">{d.writtenOffReason}</dt>
              <dd class="whitespace-pre-line">{receivable.written_off_reason ?? messages.common.none}</dd>
            </div>
          {/if}
        </dl>
        {#if receivable.status === "open" && !canWriteOff(member)}
          <p class="text-xs text-muted-foreground">{d.writeOffOwner}</p>
        {/if}
      </Panel>

      <Panel title={d.payments} testid="receivable-payments">
        {#if (receivable.payments ?? []).length === 0}
          <p class="text-[14px] text-muted-foreground">{d.noPayments}</p>
        {:else}
          <div class="overflow-x-auto rounded-lg border border-border">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{d.paymentTable.time}</TableHead>
                  <TableHead>{d.paymentTable.method}</TableHead>
                  <TableHead>{d.paymentTable.reference}</TableHead>
                  <TableHead>{d.paymentTable.where}</TableHead>
                  <TableHead class="text-end">{d.paymentTable.amount}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {#each receivable.payments ?? [] as p (p.id)}
                  <TableRow data-testid="repayment-row">
                    <TableCell class="num text-[13px]">{dateTimeIn(p.created_at, tz)}</TableCell>
                    <TableCell class="text-[13px]">{methodName(p.method_code, methods)}</TableCell>
                    <TableCell class="font-mono text-[13px]">{p.reference ?? messages.common.none}</TableCell>
                    <TableCell class="text-[13px]">{p.device_id ? d.fromDevice : d.fromAdmin}</TableCell>
                    <TableCell numeric>{formatIDR(p.amount)}</TableCell>
                  </TableRow>
                {/each}
              </TableBody>
            </Table>
          </div>
        {/if}
      </Panel>
    </div>

    {#if receivable.status === "open"}
      <RepayDialog bind:open={repayOpen} {receivable} methods={choices} {api} onsaved={saved} />
      <WriteOffDialog bind:open={writeOffOpen} {receivable} {api} onsaved={saved} />
    {/if}
  {/if}
</main>

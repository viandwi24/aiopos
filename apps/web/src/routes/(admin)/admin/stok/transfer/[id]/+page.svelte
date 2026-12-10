<script lang="ts">
// One stock transfer (PKG-01). Draft: send or cancel. Sent: receive what arrived, in one go or in steps, and close it
// short if the rest never comes. Done: the record. Every number here is the server's; nothing is added up in the
// browser except what is still due on a line (sent minus received, in whole thousandths).
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Input } from "@pos/ui/ui/input";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import ArrowLeftIcon from "phosphor-svelte/lib/ArrowLeft";
import { onMount } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { refusalKept } from "#lib/api/result.js";
import { session } from "#lib/api/session.svelte.js";
import { fill } from "#lib/catalog/text.js";
import { uuidv7 } from "#lib/ids.js";
import { businessStore } from "#lib/shell/instance.js";
import { StockAccess } from "#lib/stock/access.svelte.js";
import { StockApi, type StockTransfer, type StockTransferLine } from "#lib/stock/api.js";
import { formatQty } from "#lib/stock/qty.js";
import {
  actionsOf,
  dueText,
  remainingMilli,
  toReceiveLines,
  transferProblemText,
  transferTone,
} from "#lib/stock/transfers.js";
import { dateTimeIn } from "#lib/time.js";
import ConfirmDialog from "#lib/ui/confirm-dialog.svelte";
import PageHeader from "#lib/ui/page-header.svelte";
import { page } from "$app/state";

const m = messages.stock;
const t = m.transfers;
const d = t.detail;
const api = new StockApi(makeApiClient(), () => session.businessId);
const access = new StockAccess();
const id = $derived(page.params.id ?? "");
const tz = $derived(businessStore.timezone);

let transfer = $state<StockTransfer | null>(null);
let loadError = $state<string | null>(null);
let notFound = $state(false);
let sendOpen = $state(false);
let directOpen = $state(false);
let cancelOpen = $state(false);
let busy = $state(false);
let dialogError = $state<string | null>(null);

let typed = $state<Record<string, string>>({});
let closeShort = $state(false);
let note = $state("");
let receiptId = $state(uuidv7());
let receiveError = $state<string | null>(null);

const actions = $derived(transfer ? actionsOf(transfer, access.canTransfer) : null);

onMount(load);

async function load() {
  const r = await api.transfer(id);
  if (r.ok) {
    transfer = r.data;
    loadError = null;
    typed = {};
    closeShort = false;
    note = "";
    return;
  }
  if (r.problem.status === 404) notFound = true;
  else loadError = transferProblemText(r.problem, t.errors);
}

function name(l: StockTransferLine): string {
  return l.variant_name && l.variant_name !== l.product_name
    ? `${l.product_name} · ${l.variant_name}`
    : l.product_name;
}

async function run(call: () => ReturnType<typeof api.sendTransfer>, done: string, close: () => void) {
  if (busy) return;
  busy = true;
  dialogError = null;
  const r = await call();
  busy = false;
  if (r.ok) {
    transfer = r.data;
    close();
    toast.success(done);
    return;
  }
  dialogError = transferProblemText(r.problem, t.errors);
}

const send = () =>
  run(
    () => api.sendTransfer(id),
    d.sentDone,
    () => (sendOpen = false),
  );
const direct = () =>
  run(
    () => api.sendReceiveTransfer(id),
    d.directDone,
    () => (directOpen = false),
  );
const cancel = () =>
  run(
    () => api.cancelTransfer(id),
    d.cancelledDone,
    () => (cancelOpen = false),
  );

function receiveAll() {
  if (transfer) typed = dueText(transfer);
}

async function receive() {
  if (!transfer || busy) return;
  receiveError = null;
  const r = toReceiveLines(transfer, typed);
  if (!r.ok) {
    const line = transfer.lines.find((l) => l.variant_id === r.variantId);
    receiveError = fill(r.reason === "exceeds" ? d.exceeds : d.invalidQty, { name: line ? name(line) : "" });
    return;
  }
  if (r.lines.length === 0 && !closeShort) {
    receiveError = d.nothing;
    return;
  }
  busy = true;
  const trimmed = note.trim();
  const result = await api.receiveTransfer(id, {
    receipt_id: receiptId,
    lines: r.lines,
    ...(closeShort ? { close_short: true } : {}),
    ...(trimmed ? { note: trimmed } : {}),
  });
  busy = false;
  if (result.ok) {
    transfer = result.data;
    typed = {};
    closeShort = false;
    note = "";
    receiptId = uuidv7();
    toast.success(d.receivedDone);
    return;
  }
  receiveError = transferProblemText(result.problem, t.errors);
  if (refusalKept(result.problem)) receiptId = uuidv7();
}
</script>

<svelte:head>
  <title>{transfer ? fill(d.title, { number: transfer.number }) : t.title}</title>
</svelte:head>

<main class="grid gap-[14px]">
  <a href="/admin/stok/transfer" class="inline-flex w-fit items-center gap-1.5 text-[13px] text-muted-foreground hover:text-foreground">
    <ArrowLeftIcon class="size-4" aria-hidden="true" />{d.back}
  </a>

  {#if notFound}
    <Alert><AlertDescription>{d.notFound}</AlertDescription></Alert>
  {:else if loadError}
    <Alert variant="destructive" role="alert">
      <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
        {loadError}
        <Button size="sm" variant="outline" onclick={load}>{messages.common.retry}</Button>
      </AlertDescription>
    </Alert>
  {:else if !transfer}
    <div class="grid gap-2" role="status" aria-label={t.loading}>
      <Skeleton class="h-10 w-72" /><Skeleton class="h-40 w-full" />
    </div>
  {:else}
    {@const tr = transfer}
    <PageHeader
      title={fill(d.title, { number: transfer.number })}
      lead={fill(d.meta, { from: transfer.from_outlet_name, to: transfer.to_outlet_name, time: dateTimeIn(transfer.created_at, tz), name: transfer.created_by_name })}
    >
      {#snippet actions()}
        <Badge variant={transferTone[tr.status]} data-testid="transfer-status">{t.status[tr.status]}</Badge>
        {#if access.canTransfer && tr.status === "draft"}
          <Button variant="outline" onclick={() => ((dialogError = null), (cancelOpen = true))} data-testid="transfer-cancel">{d.cancel}</Button>
          <Button variant="outline" onclick={() => ((dialogError = null), (directOpen = true))} data-testid="transfer-direct">{d.direct}</Button>
          <Button onclick={() => ((dialogError = null), (sendOpen = true))} data-testid="transfer-send">{d.send}</Button>
        {/if}
      {/snippet}
    </PageHeader>

    {#if transfer.note}<p class="text-[14px] text-foreground-2">{transfer.note}</p>{/if}
    <p class="num text-[13px] text-muted-foreground">
      {#if transfer.sent_at}{fill(d.sent, { time: dateTimeIn(transfer.sent_at, tz) })}{/if}
      {#if transfer.closed_at && transfer.status === "received"} · {fill(d.closed, { time: dateTimeIn(transfer.closed_at, tz) })}{/if}
    </p>

    <section class="grid gap-2" aria-label={d.lines}>
      <h2 class="text-[15px] font-semibold">{d.lines}</h2>
      <div class="overflow-x-auto rounded-xl border border-border bg-card">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>{d.cols.item}</TableHead>
              <TableHead class="text-end">{d.cols.qty}</TableHead>
              {#if transfer.status !== "draft" && transfer.status !== "cancelled"}
                <TableHead class="text-end">{d.cols.received}</TableHead>
                <TableHead class="text-end">{transfer.status === "received" ? d.cols.short : d.cols.due}</TableHead>
              {/if}
              {#if actions?.receive}<TableHead class="text-end">{d.cols.receiveNow}</TableHead>{/if}
            </TableRow>
          </TableHeader>
          <TableBody>
            {#each transfer.lines as l (l.variant_id)}
              <TableRow data-testid="transfer-line">
                <TableCell class="text-[13px]">{name(l)}<span class="num block text-xs text-muted-foreground">{l.sku}</span></TableCell>
                <TableCell numeric>{formatQty(l.qty)}</TableCell>
                {#if transfer.status !== "draft" && transfer.status !== "cancelled"}
                  <TableCell numeric>{formatQty(l.received_qty)}</TableCell>
                  <TableCell numeric>{transfer.status === "received" ? formatQty(l.short_qty) : formatQty(remainingMilli(l))}</TableCell>
                {/if}
                {#if actions?.receive}
                  <TableCell class="text-end">
                    <Input
                      class="num ms-auto w-24 text-end"
                      inputmode="decimal"
                      disabled={remainingMilli(l) === 0}
                      aria-label={fill(m.transfers.form.qtyOf, { name: name(l) })}
                      bind:value={typed[l.variant_id]}
                    />
                  </TableCell>
                {/if}
              </TableRow>
            {/each}
          </TableBody>
        </Table>
      </div>
    </section>

    {#if actions?.receive}
      <section class="grid gap-3 rounded-xl border border-border bg-card p-4" aria-label={d.receive}>
        <p class="text-[13px] text-foreground-2">{d.receiveHint}</p>
        {#if receiveError}<Alert variant="destructive" role="alert"><AlertDescription>{receiveError}</AlertDescription></Alert>{/if}
        <Input placeholder={d.note} aria-label={d.note} maxlength={200} bind:value={note} />
        <label class="flex items-start gap-2 text-[13px]">
          <input type="checkbox" class="mt-0.5" bind:checked={closeShort} data-testid="transfer-close-short" />
          <span class="grid"><span>{d.closeShort}</span><span class="text-xs text-muted-foreground">{d.closeShortHint}</span></span>
        </label>
        <div class="flex flex-wrap justify-end gap-2">
          <Button type="button" variant="outline" onclick={receiveAll}>{d.receiveAll}</Button>
          <Button type="button" disabled={busy} onclick={receive} data-testid="transfer-receive">{busy ? d.receiving : d.receiveConfirm}</Button>
        </div>
      </section>
    {/if}

    {#if transfer.status !== "draft" && transfer.status !== "cancelled"}
      <section class="grid gap-2" aria-label={d.receipts}>
        <h2 class="text-[15px] font-semibold">{d.receipts}</h2>
        {#if transfer.receipts.length === 0}
          <p class="text-[13px] text-muted-foreground">{d.noReceipts}</p>
        {:else}
          <ul class="grid divide-y divide-border-2 rounded-xl border border-border bg-card">
            {#each transfer.receipts as r (r.id)}
              <li class="px-3.5 py-2.5 text-[13px]">
                <span class="num">{fill(d.receipt, { time: dateTimeIn(r.received_at, tz), name: r.received_by_name })}</span>
                {#if r.closed_short}<Badge variant="warning" class="ms-2">{d.closedShort}</Badge>{/if}
                {#if r.note}<span class="block text-muted-foreground">{r.note}</span>{/if}
              </li>
            {/each}
          </ul>
        {/if}
        <a href="/admin/stok/riwayat" class="w-fit text-[13px] text-brand-text">{d.movements}</a>
      </section>
    {/if}

    <ConfirmDialog
      bind:open={sendOpen}
      title={d.sendTitle}
      description={fill(d.sendDescription, { from: transfer.from_outlet_name })}
      confirmLabel={d.sendConfirm}
      {busy}
      error={dialogError}
      onconfirm={send}
    />
    <ConfirmDialog
      bind:open={directOpen}
      title={d.directTitle}
      description={fill(d.directDescription, { from: transfer.from_outlet_name, to: transfer.to_outlet_name })}
      confirmLabel={d.directConfirm}
      {busy}
      error={dialogError}
      onconfirm={direct}
    />
    <ConfirmDialog
      bind:open={cancelOpen}
      title={d.cancelTitle}
      description={d.cancelDescription}
      confirmLabel={d.cancelConfirm}
      destructive
      {busy}
      error={dialogError}
      onconfirm={cancel}
    />
  {/if}
</main>

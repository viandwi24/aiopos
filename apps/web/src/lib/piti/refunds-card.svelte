<script lang="ts">
// "Refund ke pelanggan via Piti" (CORE-38): the refunds the server asked Piti to pay back for the QRIS part of a cashier
// refund. A row in `needs_attention` did not pay the customer: the owner settles it with Piti or retries here (the server
// decides what a retry does). Words come from the server's `last_error`; no fee or legal text is written here.
import { formatIDR } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { toast } from "@pos/ui/ui/sonner";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import { businessStore } from "../shell/instance.js";
import { dateTimeIn } from "../time.js";
import ConfirmDialog from "../ui/confirm-dialog.svelte";
import Panel from "../ui/panel.svelte";
import type { PitiApi, ProviderRefund } from "./api.js";
import { refundAttention } from "./attention.svelte.js";
import { pitiProblemText } from "./errors.js";
import { canRetry, refundReason, refundStatusLabel, refundTone, shortRef, sortRefunds } from "./refunds.js";

let { api }: { api: PitiApi } = $props();

const m = messages.piti.refunds;
let rows = $state<ProviderRefund[]>([]);
let loaded = $state(false);
let loadError = $state<string | null>(null);
let only = $state(false);
let target = $state<ProviderRefund | null>(null);
let open = $state(false);
let busy = $state(false);
let retryError = $state<string | null>(null);
let latest = 0;

const tz = $derived(businessStore.timezone);
const shown = $derived(sortRefunds(rows));

async function load() {
  const mine = ++latest;
  loadError = null;
  const r = await api.refunds(only ? "needs_attention" : undefined);
  if (mine !== latest) return;
  loaded = true;
  if (!r.ok) {
    loadError = pitiProblemText(r.problem);
    return;
  }
  rows = r.data.data;
  refundAttention.set(r.data.needs_attention);
}

$effect(() => {
  void only;
  void load();
});

function ask(row: ProviderRefund) {
  target = row;
  retryError = null;
  open = true;
}

async function retry() {
  if (!target || busy) return;
  busy = true;
  retryError = null;
  const r = await api.retryRefund(target.id);
  busy = false;
  if (!r.ok) {
    retryError = pitiProblemText(r.problem);
    return;
  }
  open = false;
  toast.success(m.retried);
  await load();
}
</script>

<Panel title={m.title} description={m.lead} testid="piti-refunds">
  <div class="flex flex-wrap items-center gap-2" role="group" aria-label={m.title}>
    <Button size="sm" variant={only ? "outline" : "default"} onclick={() => (only = false)} data-testid="refund-filter-all">{m.filterAll}</Button>
    <Button size="sm" variant={only ? "default" : "outline"} onclick={() => (only = true)} data-testid="refund-filter-attention">
      {m.filterAttention}{#if refundAttention.count > 0} ({refundAttention.count}){/if}
    </Button>
  </div>
  {#if !loaded}
    <p class="text-[13px] text-muted-foreground" role="status">{messages.piti.loading}</p>
  {:else if loadError}
    <Alert variant="destructive" role="alert">
      <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
        {loadError}<Button size="sm" variant="outline" onclick={() => void load()}>{messages.common.retry}</Button>
      </AlertDescription>
    </Alert>
  {:else if shown.length === 0}
    <p class="text-[13px] text-muted-foreground" data-testid="refund-empty">{m.empty}</p>
  {:else}
    <ul class="grid gap-2" data-testid="refund-list">
      {#each shown as row (row.id)}
        <li class="grid gap-1 rounded-lg border border-border p-3 text-[13px]" data-testid="refund-row" data-status={row.status}>
          <div class="flex flex-wrap items-center gap-2">
            <Badge variant={refundTone(row.status)} data-testid="refund-status">{refundStatusLabel(row.status)}</Badge>
            <span class="num font-medium" data-testid="refund-amount">{formatIDR(row.amount)}</span>
            <span class="text-muted-foreground">{fill(m.attempt, { n: row.attempt })}</span>
            <a href="/admin/transaksi/{row.order_id}" class="num font-medium text-primary-strong hover:text-primary-hover" data-testid="refund-order">{fill(m.order, { number: row.order_number })}</a>
            <span class="num text-muted-foreground" data-testid="refund-ref">{m.columns.refund} {shortRef(row.refund_id)}</span>
            <span class="ms-auto text-xs text-muted-foreground">{dateTimeIn(row.updated_at, tz)}</span>
          </div>
          <p class="text-foreground-2" data-testid="refund-reason">{refundReason(row)}</p>
          {#if canRetry(row)}
            <div><Button size="sm" variant="outline" onclick={() => ask(row)} data-testid="refund-retry">{m.retry}</Button></div>
          {/if}
        </li>
      {/each}
    </ul>
  {/if}
</Panel>

<ConfirmDialog
  bind:open
  title={m.retryTitle}
  description={fill(m.retryDescription, { amount: target ? formatIDR(target.amount) : "" })}
  confirmLabel={m.retryConfirm}
  {busy}
  error={retryError}
  onconfirm={() => void retry()}
/>

<script lang="ts">
// Hasil kampanye: counts by status, the recipients, the wa.me links of a manual campaign (open, send by hand, mark
// sent) and the simulator of the mock provider. Refreshes by hand ("Segarkan") and after every action.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import { onMount } from "svelte";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import { businessStore } from "../shell/instance.js";
import { dateTimeIn } from "../time.js";
import ConfirmDialog from "../ui/confirm-dialog.svelte";
import {
  type BroadcastApi,
  broadcastProblemText,
  type Campaign,
  type Recipient,
  type RecipientStatus,
} from "./api.js";
import { segmentText } from "./pure.js";

let { api, id }: { api: BroadcastApi; id: string } = $props();
const m = messages.broadcast;
const r = m.result;

let campaign = $state<Campaign | null>(null);
let items = $state<Recipient[]>([]);
let next = $state("");
let filter = $state<RecipientStatus | "">("");
let error = $state<string | null>(null);
let notFound = $state(false);
let loading = $state(true);
let cancelOpen = $state(false);
let cancelBusy = $state(false);
let cancelError = $state<string | null>(null);
let providerReady = $state(false);
let run = 0;

onMount(() => void load());

async function load() {
  const mine = ++run;
  error = null;
  const [c, list, sum] = await Promise.all([
    api.campaign(id),
    api.recipients(id, filter || null, null),
    api.summary(),
  ]);
  if (mine !== run) return;
  loading = false;
  if (!c.ok) {
    notFound = c.problem.status === 404;
    error = notFound ? r.notFound : broadcastProblemText(c.problem);
    return;
  }
  campaign = c.data;
  if (sum.ok) providerReady = sum.data.provider_ready;
  if (!list.ok) {
    error = broadcastProblemText(list.problem);
    return;
  }
  items = list.data.items;
  next = list.data.next;
}

async function more() {
  const list = await api.recipients(id, filter || null, next);
  if (!list.ok) {
    error = broadcastProblemText(list.problem);
    return;
  }
  items = [...items, ...list.data.items];
  next = list.data.next;
}

function setFilter(value: RecipientStatus | "") {
  filter = value;
  void load();
}

// The list link can be stale (the customer may have stopped since the page was read), so the server makes the link
// again at the tap and says no when consent is gone. The tab is opened first (a browser only allows that straight
// from the tap) and pointed at WhatsApp only when the server gave a link.
async function openWhatsApp(rec: Recipient) {
  const tab = window.open("about:blank", "_blank");
  if (tab) tab.opener = null;
  const fresh = await api.recipient(id, rec.id);
  if (fresh.ok && fresh.data.wa_link) {
    if (tab) tab.location.href = fresh.data.wa_link;
    else window.location.assign(fresh.data.wa_link);
    return;
  }
  tab?.close();
  error = fresh.ok ? r.staleLink : broadcastProblemText(fresh.problem);
  await load();
}

async function markSent(rec: Recipient) {
  const result = await api.markSent(id, rec.id);
  if (!result.ok) {
    error = broadcastProblemText(result.problem);
    return;
  }
  toast.success(r.marked);
  await load();
}

async function simulate(rec: Recipient, type: "delivered" | "read" | "failed" | "stop") {
  const result = await api.simulate(rec.id, type);
  if (!result.ok) {
    error = broadcastProblemText(result.problem);
    return;
  }
  toast.success(r.simulated);
  await load();
}

async function cancel() {
  cancelBusy = true;
  cancelError = null;
  const result = await api.cancel(id);
  cancelBusy = false;
  if (!result.ok) {
    cancelError = broadcastProblemText(result.problem);
    return;
  }
  cancelOpen = false;
  toast.success(r.cancelled);
  await load();
}

async function start() {
  const result = await api.send(id);
  if (!result.ok) {
    error = broadcastProblemText(result.problem);
    return;
  }
  toast.success(r.started);
  await load();
}

const filters: (RecipientStatus | "")[] = ["", "pending", "sent", "delivered", "read", "failed", "skipped"];
const canCancel = $derived(campaign !== null && ["draft", "scheduled", "sending"].includes(campaign.status));
const counts = $derived(
  campaign
    ? ([
        ["total", campaign.stats.total],
        ["pending", campaign.stats.pending],
        ["sent", campaign.stats.sent],
        ["delivered", campaign.stats.delivered],
        ["read", campaign.stats.read],
        ["failed", campaign.stats.failed],
        ["skipped", campaign.stats.skipped],
      ] as const)
    : [],
);
</script>

<div class="grid gap-[14px]" data-testid="broadcast-result">
  {#if error}
    <Alert variant="destructive" role="alert"><AlertDescription>{error}</AlertDescription></Alert>
  {/if}
  {#if loading}
    <Skeleton class="h-24" />
  {:else if campaign}
    <div class="flex flex-wrap items-center gap-2">
      <Badge data-testid="campaign-status">{m.status[campaign.status]}</Badge>
      <span class="text-[13px] text-muted-foreground">{m.list.mode[campaign.mode]}</span>
      {#if campaign.scheduled_at && campaign.status === "scheduled"}
        <span class="text-[13px] text-muted-foreground">{fill(r.scheduledAt, { when: dateTimeIn(campaign.scheduled_at, businessStore.timezone) })}</span>
      {/if}
      <span class="flex-1"></span>
      <Button variant="outline" onclick={load}>{r.refresh}</Button>
      {#if campaign.status === "draft"}<Button onclick={start} data-testid="campaign-start">{r.start}</Button>{/if}
      {#if canCancel}<Button variant="outline" onclick={() => { cancelError = null; cancelOpen = true; }} data-testid="campaign-cancel">{r.cancel}</Button>{/if}
    </div>
    <div class="grid gap-1 rounded-lg border border-border bg-card p-3">
      <p class="text-[12px] text-muted-foreground">{r.message}</p>
      <p class="whitespace-pre-wrap text-[14px]">{campaign.body}</p>
      <p class="text-[12px] text-muted-foreground">{r.segment}: {segmentText(campaign.segment)}</p>
    </div>
    <div class="grid grid-cols-2 gap-2 sm:grid-cols-4 lg:grid-cols-7" data-testid="campaign-counts">
      {#each counts as [key, value] (key)}
        <div class="rounded-lg border border-border bg-card p-3">
          <p class="num text-[20px] font-medium" data-testid={`count-${key}`}>{value}</p>
          <p class="text-[12px] text-muted-foreground">{r.counts[key]}</p>
        </div>
      {/each}
    </div>
    {#if campaign.mode === "manual"}<p class="text-[13px] text-foreground-2">{r.manualLead}</p>{/if}
    {#if campaign.mode === "mock" && providerReady}
      <p class="text-[13px] text-muted-foreground" title={r.simulateLead}>{r.simulate}: {r.simulateLead}</p>
    {/if}
    <div class="flex flex-wrap gap-1.5" role="group" aria-label={r.table.status}>
      {#each filters as f (f)}
        <Button size="sm" variant={filter === f ? "default" : "outline"} onclick={() => setFilter(f)}>{f === "" ? r.filterAll : m.recipientStatus[f]}</Button>
      {/each}
    </div>
    {#if items.length === 0}
      <p class="text-[14px] text-muted-foreground" data-testid="recipients-empty">{r.emptyRecipients}</p>
    {:else}
      <Table data-testid="recipient-table">
        <TableHeader><TableRow><TableHead>{r.table.name}</TableHead><TableHead>{r.table.status}</TableHead><TableHead class="text-end">{r.table.action}</TableHead></TableRow></TableHeader>
        <TableBody>
          {#each items as rec (rec.id)}
            <TableRow data-testid="recipient-row">
              <TableCell class="font-medium">{rec.customer_name}</TableCell>
              <TableCell>
                {m.recipientStatus[rec.status]}
                {#if rec.skip_reason}<span class="block text-[12px] text-muted-foreground">{m.skip[rec.skip_reason]}</span>{/if}
              </TableCell>
              <TableCell class="text-end">
                <div class="flex flex-wrap justify-end gap-1.5">
                  {#if rec.wa_link}
                    <Button size="sm" variant="outline" onclick={() => openWhatsApp(rec)} data-testid="recipient-open">{r.open}</Button>
                    <Button size="sm" onclick={() => markSent(rec)} data-testid="recipient-mark">{r.markSent}</Button>
                  {/if}
                  {#if campaign.mode === "mock" && providerReady && ["sent", "delivered", "read"].includes(rec.status)}
                    {#each Object.entries(r.simulateTypes) as [type, label] (type)}
                      <Button size="sm" variant="outline" onclick={() => simulate(rec, type as "delivered" | "read" | "failed" | "stop")}>{label}</Button>
                    {/each}
                  {/if}
                </div>
              </TableCell>
            </TableRow>
          {/each}
        </TableBody>
      </Table>
      {#if next}<div><Button variant="outline" onclick={more}>{r.more}</Button></div>{/if}
    {/if}
  {/if}
</div>
<ConfirmDialog bind:open={cancelOpen} title={r.cancelTitle} description={r.cancelBody} confirmLabel={r.cancelConfirm} destructive busy={cancelBusy} error={cancelError} onconfirm={cancel} />
